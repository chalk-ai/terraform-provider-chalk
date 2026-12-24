package provider

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"connectrpc.com/connect"
	authv1 "github.com/chalk-ai/chalk-go/gen/chalk/auth/v1"
	serverv1 "github.com/chalk-ai/chalk-go/gen/chalk/server/v1"
	"github.com/chalk-ai/chalk-go/gen/chalk/server/v1/serverv1connect"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/stretchr/testify/assert"
	"google.golang.org/protobuf/proto"
)

const (
	testServiceTokenResource = "chalk_service_token.test"
	// testCredentialsEnv is the environment of the provider's own credentials.
	testCredentialsEnv = "credentials-env"
)

// serviceTokenTestServer scopes service tokens to the environment in x-chalk-env-id, as the API
// server does. chalk-go's mock server doesn't support service tokens.
type serviceTokenTestServer struct {
	*httptest.Server

	mu      sync.Mutex
	created int
	// hideEnvironment omits the environment from responses, which leaves environment_id null in
	// state, as in state written by earlier provider versions.
	hideEnvironment bool
	deleted         []string
	tokens          map[string]*authv1.DisplayServiceTokenAgent
}

func newServiceTokenTestServer(t *testing.T) *serviceTokenTestServer {
	t.Helper()
	s := &serviceTokenTestServer{tokens: map[string]*authv1.DisplayServiceTokenAgent{}}
	mux := http.NewServeMux()
	env := func(h http.Header) string {
		if id := h.Get("x-chalk-env-id"); id != "" {
			return id
		}
		return testCredentialsEnv
	}
	display := func(permissions []authv1.Permission) []*authv1.DisplayPermission {
		var out []*authv1.DisplayPermission
		for _, p := range permissions {
			out = append(out, &authv1.DisplayPermission{Permission: p})
		}
		// The API server returns permissions sorted by name, not in the order they were sent.
		slices.SortFunc(out, func(a, b *authv1.DisplayPermission) int {
			return strings.Compare(a.Permission.String(), b.Permission.String())
		})
		return out
	}

	mux.Handle(serverv1connect.AuthServiceGetTokenProcedure, connect.NewUnaryHandler(
		serverv1connect.AuthServiceGetTokenProcedure,
		func(context.Context, *connect.Request[serverv1.GetTokenRequest]) (*connect.Response[serverv1.GetTokenResponse], error) {
			return connect.NewResponse(&serverv1.GetTokenResponse{AccessToken: "test-token"}), nil
		},
	))
	mux.Handle(serverv1connect.TeamServiceCreateServiceTokenProcedure, connect.NewUnaryHandler(
		serverv1connect.TeamServiceCreateServiceTokenProcedure,
		func(_ context.Context, req *connect.Request[serverv1.CreateServiceTokenRequest]) (*connect.Response[serverv1.CreateServiceTokenResponse], error) {
			s.mu.Lock()
			defer s.mu.Unlock()
			s.created++
			id, clientID := fmt.Sprintf("id-%d", s.created), fmt.Sprintf("client-%d", s.created)
			s.tokens[clientID] = &authv1.DisplayServiceTokenAgent{
				Id: id, ClientId: clientID, Name: req.Msg.Name,
				EnvironmentId: env(req.Header()), Permissions: display(req.Msg.Permissions),
			}
			environment := env(req.Header())
			if s.hideEnvironment {
				environment = ""
			}
			return connect.NewResponse(&serverv1.CreateServiceTokenResponse{
				Agent:        &authv1.ServiceTokenAgent{Id: id, ClientId: clientID, Environment: environment},
				ClientSecret: "secret-" + clientID,
			}), nil
		},
	))
	mux.Handle(serverv1connect.TeamServiceListServiceTokensProcedure, connect.NewUnaryHandler(
		serverv1connect.TeamServiceListServiceTokensProcedure,
		func(_ context.Context, req *connect.Request[serverv1.ListServiceTokensRequest]) (*connect.Response[serverv1.ListServiceTokensResponse], error) {
			s.mu.Lock()
			defer s.mu.Unlock()
			resp := &serverv1.ListServiceTokensResponse{}
			for _, token := range s.tokens {
				if token.EnvironmentId == env(req.Header()) {
					token = proto.Clone(token).(*authv1.DisplayServiceTokenAgent)
					if s.hideEnvironment {
						token.EnvironmentId = ""
					}
					resp.Agents = append(resp.Agents, token)
				}
			}
			return connect.NewResponse(resp), nil
		},
	))
	mux.Handle(serverv1connect.TeamServiceUpdateServiceTokenProcedure, connect.NewUnaryHandler(
		serverv1connect.TeamServiceUpdateServiceTokenProcedure,
		func(_ context.Context, req *connect.Request[serverv1.UpdateServiceTokenRequest]) (*connect.Response[serverv1.UpdateServiceTokenResponse], error) {
			s.mu.Lock()
			defer s.mu.Unlock()
			token := s.tokens[req.Msg.ClientId]
			if token == nil || token.EnvironmentId != env(req.Header()) {
				return nil, connect.NewError(connect.CodeNotFound, errors.New("service token not found"))
			}
			token.Name, token.Permissions = req.Msg.Name, display(req.Msg.Permissions)
			return connect.NewResponse(&serverv1.UpdateServiceTokenResponse{}), nil
		},
	))
	mux.Handle(serverv1connect.TeamServiceDeleteServiceTokenProcedure, connect.NewUnaryHandler(
		serverv1connect.TeamServiceDeleteServiceTokenProcedure,
		func(_ context.Context, req *connect.Request[serverv1.DeleteServiceTokenRequest]) (*connect.Response[serverv1.DeleteServiceTokenResponse], error) {
			s.mu.Lock()
			defer s.mu.Unlock()
			for clientID, token := range s.tokens {
				if token.Id == req.Msg.Id && token.EnvironmentId == env(req.Header()) {
					delete(s.tokens, clientID)
					s.deleted = append(s.deleted, clientID)
					return connect.NewResponse(&serverv1.DeleteServiceTokenResponse{}), nil
				}
			}
			return nil, connect.NewError(connect.CodeNotFound, errors.New("service token not found"))
		},
	))

	s.Server = httptest.NewServer(mux)
	t.Cleanup(s.Close)
	return s
}

func serviceTokenConfig(serverURL, name, extra string) string {
	return providerConfig(serverURL) + fmt.Sprintf(`
resource "chalk_service_token" "test" {
  name        = %q
  permissions = ["PERMISSION_QUERY_ONLINE"]
  %s
}
`, name, extra)
}

func expectServiceTokenAction(action plancheck.ResourceActionType) resource.ConfigPlanChecks {
	return resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
		plancheck.ExpectResourceAction(testServiceTokenResource, action),
	}}
}

// TestServiceTokenEnvironment verifies that every call is scoped to environment_id, and that only a
// change of environment replaces the token.
func TestServiceTokenEnvironment(t *testing.T) {
	t.Parallel()
	server := newServiceTokenTestServer(t)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories(),
		CheckDestroy: func(*terraform.State) error {
			assert.Equal(t, []string{"client-1", "client-2"}, server.deleted)
			return nil
		},
		Steps: []resource.TestStep{
			{
				Config: serviceTokenConfig(server.URL, "deploy", `environment_id = "env-a"`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(testServiceTokenResource, "environment_id", "env-a"),
					resource.TestCheckResourceAttr(testServiceTokenResource, "client_secret", "secret-client-1"),
				),
			},
			{
				ResourceName:                         testServiceTokenResource,
				ImportState:                          true,
				ImportStateId:                        "env-a/client-1",
				ImportStateVerify:                    true,
				ImportStateVerifyIdentifierAttribute: "client_id",
				ImportStateVerifyIgnore:              []string{"client_secret"},
			},
			{
				Config:           serviceTokenConfig(server.URL, "renamed", `environment_id = "env-a"`),
				ConfigPlanChecks: expectServiceTokenAction(plancheck.ResourceActionUpdate),
				Check:            resource.TestCheckResourceAttr(testServiceTokenResource, "client_id", "client-1"),
			},
			{
				Config:           serviceTokenConfig(server.URL, "renamed", `environment_id = "env-b"`),
				ConfigPlanChecks: expectServiceTokenAction(plancheck.ResourceActionReplace),
				Check:            resource.TestCheckResourceAttr(testServiceTokenResource, "client_id", "client-2"),
			},
		},
	})
}

// TestServiceTokenDefaultEnvironment verifies that a token without environment_id records the
// environment it was created in, and that writing the same value into the config changes nothing.
func TestServiceTokenDefaultEnvironment(t *testing.T) {
	t.Parallel()
	server := newServiceTokenTestServer(t)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: serviceTokenConfig(server.URL, "deploy", ""),
				Check:  resource.TestCheckResourceAttr(testServiceTokenResource, "environment_id", testCredentialsEnv),
			},
			{
				ResourceName:                         testServiceTokenResource,
				ImportState:                          true,
				ImportStateId:                        "client-1",
				ImportStateVerify:                    true,
				ImportStateVerifyIdentifierAttribute: "client_id",
				ImportStateVerifyIgnore:              []string{"client_secret"},
			},
			{
				Config:           serviceTokenConfig(server.URL, "deploy", fmt.Sprintf("environment_id = %q", testCredentialsEnv)),
				ConfigPlanChecks: expectServiceTokenAction(plancheck.ResourceActionNoop),
			},
		},
	})
}

// TestServiceTokenAddEnvironmentToOldState verifies that adding environment_id to a token whose state
// doesn't record one keeps the token. Replacing it would revoke a token in use.
func TestServiceTokenAddEnvironmentToOldState(t *testing.T) {
	t.Parallel()
	server := newServiceTokenTestServer(t)
	server.hideEnvironment = true

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: serviceTokenConfig(server.URL, "deploy", ""),
				Check:  resource.TestCheckNoResourceAttr(testServiceTokenResource, "environment_id"),
			},
			{
				Config:           serviceTokenConfig(server.URL, "deploy", fmt.Sprintf("environment_id = %q", testCredentialsEnv)),
				ConfigPlanChecks: expectServiceTokenAction(plancheck.ResourceActionUpdate),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(testServiceTokenResource, "client_id", "client-1"),
					resource.TestCheckResourceAttr(testServiceTokenResource, "client_secret", "secret-client-1"),
				),
			},
		},
	})
}

// The order in which the server returns permissions must not be planned as a change, but a
// permission added or removed outside Terraform must be.
func TestServiceTokenPermissionOrder(t *testing.T) {
	t.Parallel()
	server := newServiceTokenTestServer(t)
	config := func(permissions string) string {
		return providerConfig(server.URL) + fmt.Sprintf(`
resource "chalk_service_token" "test" {
  name        = "deploy"
  permissions = [%s]
}
`, permissions)
	}
	const unsorted = `"PERMISSION_QUERY_ONLINE", "PERMISSION_QUERY_OFFLINE"`
	setOnServer := func(permissions ...authv1.Permission) func() {
		return func() {
			server.mu.Lock()
			defer server.mu.Unlock()
			for _, token := range server.tokens {
				token.Permissions = nil
				for _, p := range permissions {
					token.Permissions = append(token.Permissions, &authv1.DisplayPermission{Permission: p})
				}
			}
		}
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories(),
		Steps: []resource.TestStep{
			{Config: config(unsorted), Check: resource.TestCheckResourceAttr(testServiceTokenResource, "permissions.0", "PERMISSION_QUERY_ONLINE")},
			{Config: config(unsorted), PlanOnly: true},
			{
				PreConfig: setOnServer(authv1.Permission_PERMISSION_QUERY_ONLINE),
				Config:    config(unsorted), PlanOnly: true, ExpectNonEmptyPlan: true,
			},
			{
				PreConfig: setOnServer(authv1.Permission_PERMISSION_QUERY_OFFLINE, authv1.Permission_PERMISSION_QUERY_ONLINE, authv1.Permission_PERMISSION_DEPLOY_READ),
				Config:    config(unsorted), PlanOnly: true, ExpectNonEmptyPlan: true,
			},
			{Config: config(unsorted), ConfigPlanChecks: expectServiceTokenAction(plancheck.ResourceActionUpdate)},
			{Config: config(unsorted), PlanOnly: true},
		},
	})
}
