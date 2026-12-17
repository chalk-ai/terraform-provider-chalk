package provider

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"regexp"
	"sync"
	"testing"

	"connectrpc.com/connect"
	serverv1 "github.com/chalk-ai/chalk-go/gen/chalk/server/v1"
	"github.com/chalk-ai/chalk-go/gen/chalk/server/v1/serverv1connect"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
)

const (
	testEngineURL = "http://service-engine-test-env-id.test-namespace.svc.cluster.local:8080"
	testBranchURL = "http://ss-branch-test-env-id.test-namespace.svc.cluster.local:8080"
)

// environmentURLsTestServer holds one environment. chalk-go's mock server doesn't support
// TeamService.UpdateEnvironment.
type environmentURLsTestServer struct {
	*httptest.Server

	mu      sync.Mutex
	env     *serverv1.Environment
	updates []*serverv1.UpdateEnvironmentRequest
}

func newEnvironmentURLsTestServer(t *testing.T, env *serverv1.Environment) *environmentURLsTestServer {
	t.Helper()
	server := &environmentURLsTestServer{env: env}
	mux := http.NewServeMux()

	mux.Handle(serverv1connect.EnvironmentServiceCreateEnvironmentV2Procedure, connect.NewUnaryHandler(
		serverv1connect.EnvironmentServiceCreateEnvironmentV2Procedure,
		func(_ context.Context, req *connect.Request[serverv1.CreateEnvironmentV2Request]) (*connect.Response[serverv1.CreateEnvironmentV2Response], error) {
			server.mu.Lock()
			defer server.mu.Unlock()
			server.env = proto.Clone(req.Msg.Environment).(*serverv1.Environment)
			server.env.Id = "test-env-id"
			return connect.NewResponse(&serverv1.CreateEnvironmentV2Response{Environment: proto.Clone(server.env).(*serverv1.Environment)}), nil
		},
	))
	mux.Handle(serverv1connect.EnvironmentServiceDeleteEnvironmentProcedure, connect.NewUnaryHandler(
		serverv1connect.EnvironmentServiceDeleteEnvironmentProcedure,
		func(context.Context, *connect.Request[serverv1.DeleteEnvironmentRequest]) (*connect.Response[serverv1.DeleteEnvironmentResponse], error) {
			server.setEnvironment(nil)
			return connect.NewResponse(&serverv1.DeleteEnvironmentResponse{}), nil
		},
	))
	mux.Handle(serverv1connect.TeamServiceGetEnvProcedure, connect.NewUnaryHandler(
		serverv1connect.TeamServiceGetEnvProcedure,
		func(_ context.Context, req *connect.Request[serverv1.GetEnvRequest]) (*connect.Response[serverv1.GetEnvResponse], error) {
			server.mu.Lock()
			defer server.mu.Unlock()
			if server.env == nil || req.Header().Get("x-chalk-env-id") != server.env.Id {
				return nil, connect.NewError(connect.CodeNotFound, errors.New("environment not found"))
			}
			return connect.NewResponse(&serverv1.GetEnvResponse{Environment: proto.Clone(server.env).(*serverv1.Environment)}), nil
		},
	))
	mux.Handle(serverv1connect.TeamServiceUpdateEnvironmentProcedure, connect.NewUnaryHandler(
		serverv1connect.TeamServiceUpdateEnvironmentProcedure,
		func(_ context.Context, req *connect.Request[serverv1.UpdateEnvironmentRequest]) (*connect.Response[serverv1.UpdateEnvironmentResponse], error) {
			server.mu.Lock()
			defer server.mu.Unlock()
			if server.env == nil || req.Msg.Id != server.env.Id {
				return nil, connect.NewError(connect.CodeNotFound, errors.New("environment not found"))
			}
			server.updates = append(server.updates, proto.Clone(req.Msg).(*serverv1.UpdateEnvironmentRequest))
			for _, field := range req.Msg.UpdateMask.GetPaths() {
				switch field {
				case "service_url":
					server.env.ServiceUrl = req.Msg.Update.ServiceUrl
				case "branch_url":
					server.env.BranchUrl = req.Msg.Update.BranchUrl
				}
			}
			return connect.NewResponse(&serverv1.UpdateEnvironmentResponse{Environment: proto.Clone(server.env).(*serverv1.Environment)}), nil
		},
	))

	server.Server = httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return server
}

func (s *environmentURLsTestServer) setEnvironment(env *serverv1.Environment) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.env = env
}

func (s *environmentURLsTestServer) updateMasks() [][]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var masks [][]string
	for _, update := range s.updates {
		masks = append(masks, update.UpdateMask.GetPaths())
	}
	return masks
}

func environmentURLsConfig(serverURL string, attributes string) string {
	return servicesGatewayBindingProviderConfig(serverURL) + `
resource "chalk_unmanaged_environment_urls" "test" {
  environment_id = "test-env-id"
` + attributes + `
}
`
}

// TestUnmanagedEnvironmentURLsSingleApply verifies that URLs containing the environment ID are set in
// the apply that creates the environment, and that neither resource then plans a change.
func TestUnmanagedEnvironmentURLsSingleApply(t *testing.T) {
	t.Parallel()
	server := newEnvironmentURLsTestServer(t, nil)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: servicesGatewayBindingProviderConfig(server.URL) + `
resource "chalk_unmanaged_environment" "test" {
  name               = "test-env"
  project_id         = "test-project"
  kube_cluster_id    = "test-cluster-id"
  kube_job_namespace = "test-namespace"
}

resource "chalk_unmanaged_environment_urls" "test" {
  environment_id = chalk_unmanaged_environment.test.id
  service_url    = "http://service-engine-${chalk_unmanaged_environment.test.id}.test-namespace.svc.cluster.local:8080"
  branch_url     = "http://ss-branch-${chalk_unmanaged_environment.test.id}.test-namespace.svc.cluster.local:8080"
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("chalk_unmanaged_environment_urls.test", "service_url", testEngineURL),
					resource.TestCheckResourceAttr("chalk_unmanaged_environment_urls.test", "branch_url", testBranchURL),
					func(*terraform.State) error {
						assert.Equal(t, [][]string{{"service_url", "branch_url"}}, server.updateMasks())
						return nil
					},
				),
			},
			{
				ResourceName:                         "chalk_unmanaged_environment_urls.test",
				ImportState:                          true,
				ImportStateId:                        "test-env-id",
				ImportStateVerify:                    true,
				ImportStateVerifyIdentifierAttribute: "environment_id",
			},
		},
	})
}

// TestUnmanagedEnvironmentURLsUpdateAndDestroy verifies that only changed URLs are sent, and that
// removing URLs clears branch_url but never sends an empty service_url.
func TestUnmanagedEnvironmentURLsUpdateAndDestroy(t *testing.T) {
	t.Parallel()
	server := newEnvironmentURLsTestServer(t, &serverv1.Environment{Id: "test-env-id"})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories(),
		CheckDestroy: func(*terraform.State) error {
			server.mu.Lock()
			defer server.mu.Unlock()
			assert.Equal(t, testEngineURL, server.env.GetServiceUrl())
			assert.Equal(t, "", server.env.GetBranchUrl())
			for _, update := range server.updates {
				if update.Update.ServiceUrl != nil {
					assert.NotEmpty(t, update.Update.GetServiceUrl())
				}
			}
			return nil
		},
		Steps: []resource.TestStep{
			{Config: environmentURLsConfig(server.URL, `service_url = "`+testEngineURL+`"`)},
			{Config: environmentURLsConfig(server.URL, `service_url = "`+testEngineURL+`"
  branch_url = "`+testBranchURL+`"`)},
			{
				Config: environmentURLsConfig(server.URL, `branch_url = "`+testBranchURL+`"`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr("chalk_unmanaged_environment_urls.test", "service_url"),
					func(*terraform.State) error {
						assert.Equal(t, [][]string{{"service_url"}, {"branch_url"}}, server.updateMasks())
						return nil
					},
				),
			},
		},
	})
	require.Equal(t, [][]string{{"service_url"}, {"branch_url"}, {"branch_url"}}, server.updateMasks())
}

// TestUnmanagedEnvironmentURLsDrift verifies that a URL changed outside Terraform is restored, and
// that an environment deleted outside Terraform is removed from state.
func TestUnmanagedEnvironmentURLsDrift(t *testing.T) {
	t.Parallel()
	server := newEnvironmentURLsTestServer(t, &serverv1.Environment{Id: "test-env-id"})
	config := environmentURLsConfig(server.URL, `branch_url = "`+testBranchURL+`"`)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories(),
		Steps: []resource.TestStep{
			{Config: config},
			{
				PreConfig: func() { server.setEnvironment(&serverv1.Environment{Id: "test-env-id"}) },
				Config:    config,
				Check: func(*terraform.State) error {
					server.mu.Lock()
					defer server.mu.Unlock()
					assert.Equal(t, testBranchURL, server.env.GetBranchUrl())
					return nil
				},
			},
			{
				PreConfig:          func() { server.setEnvironment(nil) },
				RefreshState:       true,
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

func TestUnmanagedEnvironmentURLsRejectsManagedEnvironment(t *testing.T) {
	t.Parallel()
	managed := true
	server := newEnvironmentURLsTestServer(t, &serverv1.Environment{Id: "test-env-id", Managed: &managed})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      environmentURLsConfig(server.URL, `branch_url = "`+testBranchURL+`"`),
				ExpectError: regexp.MustCompile("Environment Type Mismatch"),
			},
		},
	})
	assert.Empty(t, server.updateMasks())
}

func TestUnmanagedEnvironmentURLsValidation(t *testing.T) {
	t.Parallel()
	server := newEnvironmentURLsTestServer(t, &serverv1.Environment{Id: "test-env-id"})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      environmentURLsConfig(server.URL, ""),
				ExpectError: regexp.MustCompile("Missing Attribute Configuration"),
			},
			{
				Config:      environmentURLsConfig(server.URL, `branch_url = ""`),
				ExpectError: regexp.MustCompile("must be a URL starting with"),
			},
		},
	})
}
