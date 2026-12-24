package provider

import (
	"errors"
	"regexp"
	"testing"

	"connectrpc.com/connect"
	serverv1 "github.com/chalk-ai/chalk-go/gen/chalk/server/v1"
	"github.com/chalk-ai/chalk-go/testserver"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
)

// setupMockBuilderServerTelemetry creates a mock server for telemetry resource tests.
// It tracks current spec state across Create/Update/Get operations.
func setupMockBuilderServerTelemetry(t *testing.T) *testserver.MockServer {
	server := testserver.NewMockBuilderServer(t)
	t.Cleanup(func() { server.Close() })

	var currentSpec *serverv1.TelemetryDeploymentSpec
	const deploymentID = "test-telemetry-id"
	const clusterID = "test-cluster-id"

	server.OnCreateTelemetryDeployment().WithBehavior(func(req proto.Message) (proto.Message, error) {
		createReq := req.(*serverv1.CreateTelemetryDeploymentRequest)
		currentSpec = createReq.Spec
		return &serverv1.CreateTelemetryDeploymentResponse{
			TelemetryDeploymentId: deploymentID,
		}, nil
	})

	server.OnUpdateTelemetryDeployment().WithBehavior(func(req proto.Message) (proto.Message, error) {
		updateReq := req.(*serverv1.UpdateTelemetryDeploymentRequest)
		currentSpec = updateReq.Spec
		return &serverv1.UpdateTelemetryDeploymentResponse{
			Deployment: &serverv1.TelemetryDeployment{
				Id:        deploymentID,
				ClusterId: clusterID,
				Spec:      currentSpec,
			},
		}, nil
	})

	server.OnGetTelemetryDeployment().WithBehavior(func(req proto.Message) (proto.Message, error) {
		if currentSpec == nil {
			return &serverv1.GetTelemetryDeploymentResponse{}, nil
		}
		return &serverv1.GetTelemetryDeploymentResponse{
			Deployment: &serverv1.TelemetryDeployment{
				Id:        deploymentID,
				ClusterId: clusterID,
				Spec:      currentSpec,
			},
		}, nil
	})

	server.OnDeleteTelemetryDeployment().Return(&serverv1.DeleteTelemetryDeploymentResponse{})

	return server
}

// TestTelemetryResourceCreate verifies that CreateTelemetryDeployment is called with correct spec.
func TestTelemetryResourceCreate(t *testing.T) {
	t.Parallel()
	server := setupMockBuilderServerTelemetry(t)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: providerConfig(server.URL) + `
resource "chalk_telemetry" "test" {
  kube_cluster_id = "test-cluster-id"
  clickhouse_deployment_spec = {
    version = "23.8"
  }
  otel_collector_spec = {
    version = "0.88.0"
  }
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("chalk_telemetry.test", "id", "test-telemetry-id"),
					resource.TestCheckResourceAttr("chalk_telemetry.test", "kube_cluster_id", "test-cluster-id"),
					resource.TestCheckResourceAttr("chalk_telemetry.test", "clickhouse_deployment_spec.version", "23.8"),
					resource.TestCheckResourceAttr("chalk_telemetry.test", "otel_collector_spec.version", "0.88.0"),
					func(s *terraform.State) error {
						captured := server.GetCapturedRequests("CreateTelemetryDeployment")
						require.Len(t, captured, 1, "Expected exactly one CreateTelemetryDeployment call")

						req := captured[0].(*serverv1.CreateTelemetryDeploymentRequest)
						assert.Equal(t, "test-cluster-id", req.ClusterId)
						require.NotNil(t, req.Spec)
						require.NotNil(t, req.Spec.ClickHouse)
						//lint:ignore SA1019 The version attribute is still sent to the server.
						assert.Equal(t, "23.8", req.Spec.ClickHouse.ClickHouseVersion)
						require.NotNil(t, req.Spec.Otel)
						assert.Equal(t, "0.88.0", req.Spec.Otel.OtelCollectorVersion)

						return nil
					},
				),
			},
		},
	})
}

// TestTelemetryResourceRuntime verifies that an explicitly configured runtime is sent
// as the proto enum and that removing it returns ownership to the server without drift.
// The mock mirrors the API's runtime hydration and storage-class persistence behavior.
func TestTelemetryResourceRuntime(t *testing.T) {
	t.Parallel()
	server := testserver.NewMockBuilderServer(t)
	t.Cleanup(func() { server.Close() })

	var rawRuntime serverv1.TelemetryRuntime
	storageClassName := ""
	const deploymentID = "test-telemetry-id"
	const clusterID = "test-cluster-id"

	effectiveSpec := func() *serverv1.TelemetryDeploymentSpec {
		runtime := rawRuntime
		if runtime == serverv1.TelemetryRuntime_TELEMETRY_RUNTIME_UNSPECIFIED {
			runtime = serverv1.TelemetryRuntime_TELEMETRY_RUNTIME_VECTOR
		}
		return &serverv1.TelemetryDeploymentSpec{
			TelemetryRuntime: runtime,
			ClickHouse: &serverv1.ClickHouseSpec{
				ClickHouseVersion: "23.8",
				Storage: &serverv1.KubePersistentVolumeClaim{
					Storage:          "250Gi",
					StorageClassName: storageClassName,
				},
			},
		}
	}

	server.OnCreateTelemetryDeployment().WithBehavior(func(req proto.Message) (proto.Message, error) {
		createReq := req.(*serverv1.CreateTelemetryDeploymentRequest)
		rawRuntime = createReq.Spec.TelemetryRuntime
		return &serverv1.CreateTelemetryDeploymentResponse{TelemetryDeploymentId: deploymentID}, nil
	})
	server.OnUpdateTelemetryDeployment().WithBehavior(func(req proto.Message) (proto.Message, error) {
		updateReq := req.(*serverv1.UpdateTelemetryDeploymentRequest)
		rawRuntime = updateReq.Spec.TelemetryRuntime
		// The server resolves and persists the cluster default as part of an update.
		storageClassName = "standard-rwo"
		return &serverv1.UpdateTelemetryDeploymentResponse{
			Deployment: &serverv1.TelemetryDeployment{
				Id: deploymentID, ClusterId: clusterID, Spec: effectiveSpec(),
			},
		}, nil
	})
	server.OnGetTelemetryDeployment().WithBehavior(func(req proto.Message) (proto.Message, error) {
		return &serverv1.GetTelemetryDeploymentResponse{
			Deployment: &serverv1.TelemetryDeployment{
				Id: deploymentID, ClusterId: clusterID, Spec: effectiveSpec(),
			},
		}, nil
	})
	server.OnDeleteTelemetryDeployment().Return(&serverv1.DeleteTelemetryDeploymentResponse{})

	otelConfig := providerConfig(server.URL) + `
resource "chalk_telemetry" "test" {
  kube_cluster_id = "test-cluster-id"
  runtime         = "otel"
  clickhouse_deployment_spec = {
    version = "23.8"
    storage = { storage = "250Gi" }
  }
}
`
	vectorConfig := providerConfig(server.URL) + `
resource "chalk_telemetry" "test" {
  kube_cluster_id = "test-cluster-id"
  runtime         = "vector"
  clickhouse_deployment_spec = {
    version = "23.8"
    storage = { storage = "250Gi" }
  }
}
`
	defaultConfig := providerConfig(server.URL) + `
resource "chalk_telemetry" "test" {
  kube_cluster_id = "test-cluster-id"
  clickhouse_deployment_spec = {
    version = "23.8"
    storage = { storage = "250Gi" }
  }
}
`

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: otelConfig,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("chalk_telemetry.test", "runtime", telemetryRuntimeOtel),
					func(s *terraform.State) error {
						captured := server.GetCapturedRequests("CreateTelemetryDeployment")
						require.Len(t, captured, 1)
						req := captured[0].(*serverv1.CreateTelemetryDeploymentRequest)
						assert.Equal(t, serverv1.TelemetryRuntime_TELEMETRY_RUNTIME_OTEL, req.Spec.TelemetryRuntime)
						return nil
					},
				),
			},
			{
				Config:             otelConfig,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: vectorConfig,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("chalk_telemetry.test", "runtime", telemetryRuntimeVector),
					resource.TestCheckNoResourceAttr("chalk_telemetry.test", "clickhouse_deployment_spec.storage.storage_class_name"),
					func(s *terraform.State) error {
						captured := server.GetCapturedRequests("UpdateTelemetryDeployment")
						require.NotEmpty(t, captured)
						req := captured[len(captured)-1].(*serverv1.UpdateTelemetryDeploymentRequest)
						assert.Equal(t, []string{"telemetry_runtime"}, req.UpdateMask.Paths)
						assert.Equal(t, serverv1.TelemetryRuntime_TELEMETRY_RUNTIME_VECTOR, req.Spec.TelemetryRuntime)
						assert.Empty(t, req.Spec.GetClickHouse().GetStorage().GetStorageClassName())
						return nil
					},
				),
			},
			{
				Config:             vectorConfig,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				ResourceName:  "chalk_telemetry.test",
				ImportState:   true,
				ImportStateId: deploymentID,
			},
			{
				Config:             vectorConfig,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: otelConfig,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("chalk_telemetry.test", "runtime", telemetryRuntimeOtel),
					func(s *terraform.State) error {
						captured := server.GetCapturedRequests("UpdateTelemetryDeployment")
						require.NotEmpty(t, captured)
						req := captured[len(captured)-1].(*serverv1.UpdateTelemetryDeploymentRequest)
						assert.Equal(t, []string{"telemetry_runtime"}, req.UpdateMask.Paths)
						assert.Equal(t, serverv1.TelemetryRuntime_TELEMETRY_RUNTIME_OTEL, req.Spec.TelemetryRuntime)
						return nil
					},
				),
			},
			{
				Config:             otelConfig,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: defaultConfig,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr("chalk_telemetry.test", "runtime"),
					func(s *terraform.State) error {
						captured := server.GetCapturedRequests("UpdateTelemetryDeployment")
						require.NotEmpty(t, captured)
						req := captured[len(captured)-1].(*serverv1.UpdateTelemetryDeploymentRequest)
						assert.Equal(t, []string{"telemetry_runtime"}, req.UpdateMask.Paths)
						assert.Equal(t, serverv1.TelemetryRuntime_TELEMETRY_RUNTIME_UNSPECIFIED, req.Spec.TelemetryRuntime)
						return nil
					},
				),
			},
			{
				Config:             defaultConfig,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestTelemetryResourceRuntimeRejectsInvalidValue(t *testing.T) {
	t.Parallel()
	server := setupMockBuilderServerTelemetry(t)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: providerConfig(server.URL) + `
resource "chalk_telemetry" "test" {
  kube_cluster_id  = "test-cluster-id"
  runtime         = "invalid"
}
`,
				ExpectError: regexp.MustCompile(`Attribute runtime value must be one of`),
			},
		},
	})
}

// TestTelemetryResourceUpdate verifies that UpdateTelemetryDeployment is called for updates.
func TestTelemetryResourceUpdate(t *testing.T) {
	t.Parallel()
	server := setupMockBuilderServerTelemetry(t)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: providerConfig(server.URL) + `
resource "chalk_telemetry" "test" {
  kube_cluster_id = "test-cluster-id"
  clickhouse_deployment_spec = {
    version = "23.8"
  }
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("chalk_telemetry.test", "clickhouse_deployment_spec.version", "23.8"),
				),
			},
			{
				Config: providerConfig(server.URL) + `
resource "chalk_telemetry" "test" {
  kube_cluster_id = "test-cluster-id"
  clickhouse_deployment_spec = {
    version = "24.1"
  }
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("chalk_telemetry.test", "clickhouse_deployment_spec.version", "24.1"),
					func(s *terraform.State) error {
						captured := server.GetCapturedRequests("UpdateTelemetryDeployment")
						require.NotEmpty(t, captured, "Expected at least one UpdateTelemetryDeployment call")
						return nil
					},
				),
			},
		},
	})
}

// TestTelemetryResourceUpdateFieldMask verifies that the field mask contains only the changed top-level field.
func TestTelemetryResourceUpdateFieldMask(t *testing.T) {
	t.Parallel()
	server := setupMockBuilderServerTelemetry(t)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: providerConfig(server.URL) + `
resource "chalk_telemetry" "test" {
  kube_cluster_id = "test-cluster-id"
  clickhouse_deployment_spec = {
    version = "23.8"
  }
  otel_collector_spec = {
    version = "0.88.0"
  }
}
`,
			},
			{
				Config: providerConfig(server.URL) + `
resource "chalk_telemetry" "test" {
  kube_cluster_id = "test-cluster-id"
  clickhouse_deployment_spec = {
    version = "24.1"
  }
  otel_collector_spec = {
    version = "0.88.0"
  }
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					func(s *terraform.State) error {
						captured := server.GetCapturedRequests("UpdateTelemetryDeployment")
						require.NotEmpty(t, captured, "Expected at least one UpdateTelemetryDeployment call")

						req := captured[len(captured)-1].(*serverv1.UpdateTelemetryDeploymentRequest)
						assert.NotNil(t, req.UpdateMask, "Expected UpdateMask to be set")
						assert.Equal(t, []string{"click_house.click_house_version"}, req.UpdateMask.Paths,
							"Expected only the changed ClickHouse leaf in the field mask")
						require.NotNil(t, req.Spec.ClickHouse)
						//lint:ignore SA1019 The version attribute is still sent to the server.
						assert.Equal(t, "24.1", req.Spec.ClickHouse.ClickHouseVersion)

						return nil
					},
				),
			},
		},
	})
}

// TestTelemetryResourceUpdateOtelFieldMask verifies that only the modelled otel leaves are masked when otel changes,
// so unmodelled server-side settings such as toleration_mode survive.
func TestTelemetryResourceUpdateOtelFieldMask(t *testing.T) {
	t.Parallel()
	server := setupMockBuilderServerTelemetry(t)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: providerConfig(server.URL) + `
resource "chalk_telemetry" "test" {
  kube_cluster_id = "test-cluster-id"
  clickhouse_deployment_spec = {
    version = "23.8"
  }
  otel_collector_spec = {
    version = "0.88.0"
  }
}
`,
			},
			{
				Config: providerConfig(server.URL) + `
resource "chalk_telemetry" "test" {
  kube_cluster_id = "test-cluster-id"
  clickhouse_deployment_spec = {
    version = "23.8"
  }
  otel_collector_spec = {
    version = "0.89.0"
  }
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					func(s *terraform.State) error {
						captured := server.GetCapturedRequests("UpdateTelemetryDeployment")
						require.NotEmpty(t, captured, "Expected at least one UpdateTelemetryDeployment call")

						req := captured[len(captured)-1].(*serverv1.UpdateTelemetryDeploymentRequest)
						assert.NotNil(t, req.UpdateMask, "Expected UpdateMask to be set")
						assert.Equal(t, []string{"otel.otel_collector_version", "otel.request", "otel.limit"}, req.UpdateMask.Paths,
							"Expected only the modelled otel leaves in field mask")
						require.NotNil(t, req.Spec.Otel)
						assert.Equal(t, "0.89.0", req.Spec.Otel.OtelCollectorVersion)

						return nil
					},
				),
			},
		},
	})
}

// TestTelemetryResourceUpdateAggregatorFieldMask verifies that only the modelled aggregator leaves are masked when
// aggregator changes, so replicas, max_replicas and sink settings survive.
func TestTelemetryResourceUpdateAggregatorFieldMask(t *testing.T) {
	t.Parallel()
	server := setupMockBuilderServerTelemetry(t)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: providerConfig(server.URL) + `
resource "chalk_telemetry" "test" {
  kube_cluster_id = "test-cluster-id"
  clickhouse_deployment_spec = {
    version = "23.8"
  }
  aggregator_spec = {
    image_version = "1.0.0"
  }
}
`,
			},
			{
				Config: providerConfig(server.URL) + `
resource "chalk_telemetry" "test" {
  kube_cluster_id = "test-cluster-id"
  clickhouse_deployment_spec = {
    version = "23.8"
  }
  aggregator_spec = {
    image_version = "1.1.0"
  }
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					func(s *terraform.State) error {
						captured := server.GetCapturedRequests("UpdateTelemetryDeployment")
						require.NotEmpty(t, captured, "Expected at least one UpdateTelemetryDeployment call")

						req := captured[len(captured)-1].(*serverv1.UpdateTelemetryDeploymentRequest)
						assert.NotNil(t, req.UpdateMask, "Expected UpdateMask to be set")
						assert.Equal(t, []string{"aggregator.image_version", "aggregator.request"}, req.UpdateMask.Paths,
							"Expected only the modelled aggregator leaves in field mask")
						require.NotNil(t, req.Spec.Aggregator)
						assert.Equal(t, "1.1.0", req.Spec.Aggregator.ImageVersion)

						return nil
					},
				),
			},
		},
	})
}

// TestTelemetryResourceNoOpUpdate verifies no RPC call is made when no fields change.
func TestTelemetryResourceNoOpUpdate(t *testing.T) {
	t.Parallel()
	server := setupMockBuilderServerTelemetry(t)

	config := providerConfig(server.URL) + `
resource "chalk_telemetry" "test" {
  kube_cluster_id = "test-cluster-id"
  clickhouse_deployment_spec = {
    version = "23.8"
  }
}
`

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories(),
		Steps: []resource.TestStep{
			{Config: config},
			{
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					func(s *terraform.State) error {
						createCalls := server.GetCapturedRequests("CreateTelemetryDeployment")
						updateCalls := server.GetCapturedRequests("UpdateTelemetryDeployment")

						assert.Len(t, createCalls, 1, "Expected exactly one CreateTelemetryDeployment call")
						assert.Empty(t, updateCalls, "Expected no UpdateTelemetryDeployment calls for no-op update")

						return nil
					},
				),
			},
		},
	})
}

// TestTelemetryResourceServerDefaults verifies that when the server returns defaults for unconfigured
// specs, the provider does not show drift on subsequent plans (the original bug).
func TestTelemetryResourceServerDefaults(t *testing.T) {
	t.Parallel()
	server := testserver.NewMockBuilderServer(t)
	t.Cleanup(func() { server.Close() })

	const deploymentID = "test-telemetry-id"
	const clusterID = "test-cluster-id"

	// Server always returns the hydrated runtime and all three specs with defaults,
	// regardless of what was sent.
	serverDefaultSpec := &serverv1.TelemetryDeploymentSpec{
		TelemetryRuntime: serverv1.TelemetryRuntime_TELEMETRY_RUNTIME_VECTOR,
		ClickHouse: &serverv1.ClickHouseSpec{
			ClickHouseVersion: "23.8",
		},
		Otel: &serverv1.OtelCollectorSpec{
			OtelCollectorVersion: "0.88.0",
		},
		Aggregator: &serverv1.AggregatorSpec{
			ImageVersion: "1.0.0",
		},
	}

	server.OnCreateTelemetryDeployment().Return(&serverv1.CreateTelemetryDeploymentResponse{
		TelemetryDeploymentId: deploymentID,
	})
	server.OnGetTelemetryDeployment().Return(&serverv1.GetTelemetryDeploymentResponse{
		Deployment: &serverv1.TelemetryDeployment{
			Id:        deploymentID,
			ClusterId: clusterID,
			Spec:      serverDefaultSpec,
		},
	})
	server.OnDeleteTelemetryDeployment().Return(&serverv1.DeleteTelemetryDeploymentResponse{})

	// User only configures clickhouse; server fills in otel and aggregator as defaults.
	config := providerConfig(server.URL) + `
resource "chalk_telemetry" "test" {
  kube_cluster_id = "test-cluster-id"
  clickhouse_deployment_spec = {
    version = "23.8"
  }
}
`

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories(),
		Steps: []resource.TestStep{
			// Step 1: apply should succeed (no "inconsistent result after apply" error).
			{
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr("chalk_telemetry.test", "runtime"),
					func(s *terraform.State) error {
						captured := server.GetCapturedRequests("CreateTelemetryDeployment")
						require.Len(t, captured, 1)
						req := captured[0].(*serverv1.CreateTelemetryDeploymentRequest)
						assert.Equal(t, serverv1.TelemetryRuntime_TELEMETRY_RUNTIME_UNSPECIFIED, req.Spec.TelemetryRuntime)
						return nil
					},
				),
			},
			// Step 2: re-plan with same config should show no changes despite server returning defaults.
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

// TestTelemetryResourceCreateError verifies proper error handling when Create RPC fails.
func TestTelemetryResourceCreateError(t *testing.T) {
	t.Parallel()
	server := testserver.NewMockBuilderServer(t)
	t.Cleanup(func() { server.Close() })
	server.OnCreateTelemetryDeployment().ReturnError(
		connect.NewError(connect.CodeInvalidArgument, errors.New("clickhouse-version-invalid")))

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: providerConfig(server.URL) + `
resource "chalk_telemetry" "test" {
  kube_cluster_id = "test-cluster-id"
  clickhouse_deployment_spec = {
    version = "invalid"
  }
}
`,
				ExpectError: regexp.MustCompile("clickhouse-version-invalid"),
			},
		},
	})
}

// TestTelemetryResourceUpdateError verifies proper error handling when Update RPC fails.
func TestTelemetryResourceUpdateError(t *testing.T) {
	t.Parallel()
	server := setupMockBuilderServerTelemetry(t)

	server.Reset()
	server.OnCreateTelemetryDeployment().Return(&serverv1.CreateTelemetryDeploymentResponse{
		TelemetryDeploymentId: "test-telemetry-id",
	})
	server.OnGetTelemetryDeployment().Return(&serverv1.GetTelemetryDeploymentResponse{
		Deployment: &serverv1.TelemetryDeployment{
			Id:        "test-telemetry-id",
			ClusterId: "test-cluster-id",
			Spec: &serverv1.TelemetryDeploymentSpec{
				ClickHouse: &serverv1.ClickHouseSpec{
					ClickHouseVersion: "23.8",
				},
			},
		},
	})
	server.OnUpdateTelemetryDeployment().ReturnError(
		connect.NewError(connect.CodeResourceExhausted, errors.New("quota exceeded")))
	server.OnDeleteTelemetryDeployment().Return(&serverv1.DeleteTelemetryDeploymentResponse{})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: providerConfig(server.URL) + `
resource "chalk_telemetry" "test" {
  kube_cluster_id = "test-cluster-id"
  clickhouse_deployment_spec = {
    version = "23.8"
  }
}
`,
			},
			{
				Config: providerConfig(server.URL) + `
resource "chalk_telemetry" "test" {
  kube_cluster_id = "test-cluster-id"
  clickhouse_deployment_spec = {
    version = "24.1"
  }
}
`,
				ExpectError: regexp.MustCompile("quota exceeded"),
			},
		},
	})
}

// TestTelemetryResourceCustomerVectorAggregator verifies both exporters round-trip faithfully.
func TestTelemetryResourceCustomerVectorAggregator(t *testing.T) {
	t.Parallel()
	server := setupMockBuilderServerTelemetry(t)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: providerConfig(server.URL) + `
resource "chalk_telemetry" "test" {
  kube_cluster_id = "test-cluster-id"
  exporters = {
    datadog = {
      api_key_secret_reference = "arn:aws:secretsmanager:us-west-2:123456789012:secret:dd-abc123"
      api_host                 = "datadoghq.eu"
      logs                     = { enabled = true }
      traces                   = {}
      metrics                  = { enabled = false }
    }
    otlp = {
      url                                   = "https://otlp.example.com/v1/metrics"
      authorization_header_secret_reference = "arn:aws:secretsmanager:us-west-2:123456789012:secret:otlp-def456"
    }
  }
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("chalk_telemetry.test", "exporters.datadog.api_host", "datadoghq.eu"),
					resource.TestCheckResourceAttr("chalk_telemetry.test", "exporters.datadog.logs.enabled", "true"),
					resource.TestCheckResourceAttr("chalk_telemetry.test", "exporters.otlp.url", "https://otlp.example.com/v1/metrics"),
					func(s *terraform.State) error {
						captured := server.GetCapturedRequests("CreateTelemetryDeployment")
						require.Len(t, captured, 1, "Expected exactly one CreateTelemetryDeployment call")

						req := captured[0].(*serverv1.CreateTelemetryDeploymentRequest)
						agg := req.Spec.GetCustomerVectorAggregator()
						require.NotNil(t, agg)

						dd := agg.GetDatadogExport()
						require.NotNil(t, dd)
						assert.Equal(t, "arn:aws:secretsmanager:us-west-2:123456789012:secret:dd-abc123", dd.GetApiKeySecretArn())
						assert.Equal(t, "datadoghq.eu", dd.GetApiHost())

						require.NotNil(t, dd.GetLogs())
						assert.Equal(t, true, dd.GetLogs().GetEnabled())
						// An empty block must round-trip as a present message with enabled unset.
						require.NotNil(t, dd.GetTraces())
						assert.Nil(t, dd.GetTraces().Enabled)
						require.NotNil(t, dd.GetMetrics())
						assert.Equal(t, false, dd.GetMetrics().GetEnabled())

						otlp := agg.GetOtlpMetricsExport()
						require.NotNil(t, otlp)
						assert.Equal(t, "https://otlp.example.com/v1/metrics", otlp.GetUrl())
						assert.Equal(t, "arn:aws:secretsmanager:us-west-2:123456789012:secret:otlp-def456", otlp.GetAuthorizationHeaderSecretArn())

						return nil
					},
				),
			},
		},
	})
}

// TestTelemetryResourceCustomerVectorAggregatorFieldMask verifies the mask names only owned
// leaves of the changed exporter, so unmodelled fields and the unchanged exporter survive.
func TestTelemetryResourceCustomerVectorAggregatorFieldMask(t *testing.T) {
	t.Parallel()
	server := setupMockBuilderServerTelemetry(t)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: providerConfig(server.URL) + `
resource "chalk_telemetry" "test" {
  kube_cluster_id = "test-cluster-id"
  exporters = {
    datadog = {
      api_key_secret_reference = "arn:aws:secretsmanager:us-west-2:123456789012:secret:dd-abc123"
      logs                     = { enabled = true }
    }
    otlp = {
      url = "https://otlp.example.com/v1/metrics"
    }
  }
}
`,
			},
			{
				Config: providerConfig(server.URL) + `
resource "chalk_telemetry" "test" {
  kube_cluster_id = "test-cluster-id"
  exporters = {
    datadog = {
      api_key_secret_reference = "arn:aws:secretsmanager:us-west-2:123456789012:secret:dd-abc123"
      logs                     = { enabled = false }
    }
    otlp = {
      url = "https://otlp.example.com/v1/metrics"
    }
  }
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					func(s *terraform.State) error {
						captured := server.GetCapturedRequests("UpdateTelemetryDeployment")
						require.NotEmpty(t, captured, "Expected at least one UpdateTelemetryDeployment call")

						req := captured[len(captured)-1].(*serverv1.UpdateTelemetryDeploymentRequest)
						require.NotNil(t, req.UpdateMask)
						assert.Equal(t, []string{
							"customer_vector_aggregator.datadog_export.api_key_secret_arn",
							"customer_vector_aggregator.datadog_export.api_host",
							"customer_vector_aggregator.datadog_export.logs.enabled",
							"customer_vector_aggregator.datadog_export.traces",
							"customer_vector_aggregator.datadog_export.metrics",
						}, req.UpdateMask.Paths)

						return nil
					},
				),
			},
		},
	})
}

// TestTelemetryResourceCustomerVectorAggregatorEmptyBlock verifies an empty block is
// rejected up front; it would otherwise drift forever since state reads it back as unset.
func TestTelemetryResourceCustomerVectorAggregatorEmptyBlock(t *testing.T) {
	t.Parallel()
	server := setupMockBuilderServerTelemetry(t)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: providerConfig(server.URL) + `
resource "chalk_telemetry" "test" {
  kube_cluster_id            = "test-cluster-id"
  exporters = {}
}
`,
				ExpectError: regexp.MustCompile("At least one attribute"),
			},
		},
	})
}

// TestTelemetryResourceCustomerVectorAggregatorOmitted verifies exporters configured
// outside Terraform are not adopted into state and planned away.
func TestTelemetryResourceCustomerVectorAggregatorOmitted(t *testing.T) {
	t.Parallel()
	server := setupMockBuilderServerTelemetry(t)

	server.OnGetTelemetryDeployment().WithBehavior(func(req proto.Message) (proto.Message, error) {
		return &serverv1.GetTelemetryDeploymentResponse{
			Deployment: &serverv1.TelemetryDeployment{
				Id:        "test-telemetry-id",
				ClusterId: "test-cluster-id",
				Spec: &serverv1.TelemetryDeploymentSpec{
					CustomerVectorAggregator: &serverv1.CustomerVectorAggregatorConfig{
						Replicas: proto.Int32(3),
						OtlpMetricsExport: &serverv1.CustomerVectorAggregatorOtlpMetricsExportConfig{
							Url: "https://external.example.com/v1/metrics",
						},
					},
				},
			},
		}, nil
	})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: providerConfig(server.URL) + `
resource "chalk_telemetry" "test" {
  kube_cluster_id = "test-cluster-id"
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr("chalk_telemetry.test", "exporters.datadog"),
				),
			},
		},
	})
}

// TestTelemetryResourceCustomerVectorAggregatorUnownedExporter verifies owning one exporter
// does not adopt the other when another client configures it.
func TestTelemetryResourceCustomerVectorAggregatorUnownedExporter(t *testing.T) {
	t.Parallel()
	server := testserver.NewMockBuilderServer(t)
	t.Cleanup(func() { server.Close() })

	var currentSpec *serverv1.TelemetryDeploymentSpec
	server.OnCreateTelemetryDeployment().WithBehavior(func(req proto.Message) (proto.Message, error) {
		currentSpec = req.(*serverv1.CreateTelemetryDeploymentRequest).Spec
		return &serverv1.CreateTelemetryDeploymentResponse{TelemetryDeploymentId: "test-telemetry-id"}, nil
	})
	server.OnGetTelemetryDeployment().WithBehavior(func(req proto.Message) (proto.Message, error) {
		spec := proto.Clone(currentSpec).(*serverv1.TelemetryDeploymentSpec)
		spec.CustomerVectorAggregator.DatadogExport = &serverv1.CustomerVectorAggregatorDatadogExportConfig{
			ApiKeySource: &serverv1.CustomerVectorAggregatorDatadogExportConfig_ApiKeySecretArn{
				ApiKeySecretArn: "arn:aws:secretsmanager:us-west-2:123456789012:secret:dashboard-dd",
			},
			Logs: &serverv1.CustomerVectorAggregatorDatadogSignalExportSpec{},
		}
		return &serverv1.GetTelemetryDeploymentResponse{
			Deployment: &serverv1.TelemetryDeployment{Id: "test-telemetry-id", ClusterId: "test-cluster-id", Spec: spec},
		}, nil
	})
	server.OnDeleteTelemetryDeployment().Return(&serverv1.DeleteTelemetryDeploymentResponse{})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: providerConfig(server.URL) + `
resource "chalk_telemetry" "test" {
  kube_cluster_id = "test-cluster-id"
  exporters = {
    otlp = {
      url = "https://otlp.example.com/v1/metrics"
    }
  }
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("chalk_telemetry.test", "exporters.otlp.url", "https://otlp.example.com/v1/metrics"),
					resource.TestCheckNoResourceAttr("chalk_telemetry.test", "exporters.datadog"),
				),
			},
		},
	})
}
