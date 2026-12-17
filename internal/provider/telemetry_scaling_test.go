package provider

import (
	"fmt"
	"strings"
	"testing"

	serverv1 "github.com/chalk-ai/chalk-go/gen/chalk/server/v1"
	"github.com/chalk-ai/chalk-go/testserver"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
)

// overwriteMasked mirrors the server's fmutils.Overwrite: each masked path is copied
// from src into dst, creating parent messages as needed and clearing unset leaves.
func overwriteMasked(t *testing.T, src, dst proto.Message, paths []string) {
	t.Helper()
	for _, p := range paths {
		s, d := src.ProtoReflect(), dst.ProtoReflect()
		names := strings.Split(p, ".")
		for i, name := range names {
			fd := d.Descriptor().Fields().ByName(protoreflect.Name(name))
			require.NotNil(t, fd, "unknown mask path %q", p)
			if i == len(names)-1 {
				if s != nil && s.Has(fd) {
					d.Set(fd, s.Get(fd))
				} else {
					d.Clear(fd)
				}
				break
			}
			if s != nil && s.Has(fd) {
				s = s.Get(fd).Message()
			} else {
				s = nil
			}
			d = d.Mutable(fd).Message()
		}
	}
}

// uiSetSpec is the state a deployment reaches after settings are applied through the
// Chalk UI: autoscaling, customer aggregator sizing, the StatsD port and a toleration.
func uiSetSpec(spec *serverv1.TelemetryDeploymentSpec) {
	if spec.Aggregator == nil {
		spec.Aggregator = &serverv1.AggregatorSpec{}
	}
	spec.Aggregator.Replicas = proto.Int32(1)
	spec.Aggregator.MaxReplicas = proto.Int32(10)
	if spec.Otel != nil {
		spec.Otel.TolerationMode = serverv1.TelemetryCollectorTolerationMode(1)
	}
	if spec.CustomerVectorAggregator == nil {
		spec.CustomerVectorAggregator = &serverv1.CustomerVectorAggregatorConfig{}
	}
	spec.CustomerVectorAggregator.Request = &serverv1.KubeResourceConfig{Cpu: "4", Memory: "8Gi", EphemeralStorage: "8Gi"}
	spec.CustomerVectorAggregator.MaxReplicas = proto.Int32(5)
	spec.VectorStatsd = &serverv1.VectorStatsdSpec{ListenOnStandardUdpPort: new(false)}
}

// Reproduces moving a UI-configured deployment under Terraform: unmanaged settings must
// survive edits to other blocks, adopting them must not plan a diff afterwards, and
// removing them must relinquish rather than clear.
func TestTelemetryResourceScalingAdoption(t *testing.T) {
	t.Parallel()
	server := testserver.NewMockBuilderServer(t)
	t.Cleanup(server.Close)
	var current *serverv1.TelemetryDeploymentSpec
	var masks [][]string
	deployment := func() *serverv1.TelemetryDeployment {
		return &serverv1.TelemetryDeployment{Id: "test-telemetry-id", ClusterId: "test-cluster-id", Spec: proto.Clone(current).(*serverv1.TelemetryDeploymentSpec)}
	}
	server.OnCreateTelemetryDeployment().WithBehavior(func(req proto.Message) (proto.Message, error) {
		current = proto.Clone(req.(*serverv1.CreateTelemetryDeploymentRequest).Spec).(*serverv1.TelemetryDeploymentSpec)
		uiSetSpec(current)
		return &serverv1.CreateTelemetryDeploymentResponse{TelemetryDeploymentId: "test-telemetry-id"}, nil
	})
	server.OnGetTelemetryDeployment().WithBehavior(func(proto.Message) (proto.Message, error) {
		return &serverv1.GetTelemetryDeploymentResponse{Deployment: deployment()}, nil
	})
	server.OnUpdateTelemetryDeployment().WithBehavior(func(req proto.Message) (proto.Message, error) {
		r := req.(*serverv1.UpdateTelemetryDeploymentRequest)
		masks = append(masks, r.UpdateMask.Paths)
		_, err := fieldmaskpb.New(&serverv1.TelemetryDeploymentSpec{}, r.UpdateMask.Paths...)
		require.NoError(t, err)
		overwriteMasked(t, r.Spec, current, r.UpdateMask.Paths)
		return &serverv1.UpdateTelemetryDeploymentResponse{Deployment: deployment()}, nil
	})
	server.OnDeleteTelemetryDeployment().Return(&serverv1.DeleteTelemetryDeploymentResponse{})

	config := func(image, extra string) string {
		return providerConfig(server.URL) + fmt.Sprintf(`
resource "chalk_telemetry" "test" {
  kube_cluster_id = "test-cluster-id"
  runtime         = "vector"
  otel_collector_spec = {
    version = "latest"
    request = { cpu = "100m", memory = "128Mi", ephemeral_storage = "2Gi" }
  }
  aggregator_spec = {
    image_version = %q
    request       = { cpu = "6", memory = "4Gi", ephemeral_storage = "8Gi" }
  }
  exporters = {
    datadog = {
      api_key_secret_reference = "arn:aws:secretsmanager:us-east-1:123:secret:dd"
      traces  = { enabled = true }
      logs    = { enabled = false }
      metrics = { enabled = false }
    }
  }
  %s
}
`, image, extra)
	}
	const scaling = `
  aggregator_scaling  = { replicas = 1, max_replicas = %d }
  customer_aggregator = {
    request      = { cpu = "4", memory = "8Gi" }
    max_replicas = 5
  }
  vector_statsd = { listen_on_standard_udp_port = false }
`
	uiValuesIntact := func(maxReplicas int32) resource.TestCheckFunc {
		return func(*terraform.State) error {
			assert.Equal(t, int32(1), current.GetAggregator().GetReplicas())
			assert.Equal(t, maxReplicas, current.GetAggregator().GetMaxReplicas())
			assert.Equal(t, serverv1.TelemetryCollectorTolerationMode(1), current.GetOtel().GetTolerationMode())
			cva := current.GetCustomerVectorAggregator()
			assert.Equal(t, "8Gi", cva.GetRequest().GetEphemeralStorage())
			assert.Equal(t, int32(5), cva.GetMaxReplicas())
			assert.True(t, cva.GetDatadogExport().GetTraces().GetEnabled())
			require.NotNil(t, current.GetVectorStatsd().ListenOnStandardUdpPort)
			assert.False(t, current.GetVectorStatsd().GetListenOnStandardUdpPort())
			return nil
		}
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories(),
		Steps: []resource.TestStep{
			{Config: config("latest", ""), Check: uiValuesIntact(10)},
			// Editing aggregator_spec no longer resets UI-set replicas or sink settings.
			{Config: config("v2", ""), Check: resource.ComposeAggregateTestCheckFunc(
				uiValuesIntact(10),
				func(*terraform.State) error {
					assert.Equal(t, []string{"aggregator.image_version", "aggregator.request"}, masks[len(masks)-1])
					assert.Equal(t, "v2", current.GetAggregator().GetImageVersion())
					return nil
				},
			)},
			// Adopting the UI values into Terraform writes only the configured leaves.
			{Config: config("v2", fmt.Sprintf(scaling, 10)), Check: resource.ComposeAggregateTestCheckFunc(
				uiValuesIntact(10),
				resource.TestCheckResourceAttr("chalk_telemetry.test", "aggregator_scaling.max_replicas", "10"),
				resource.TestCheckResourceAttr("chalk_telemetry.test", "customer_aggregator.request.cpu", "4"),
				resource.TestCheckNoResourceAttr("chalk_telemetry.test", "customer_aggregator.request.ephemeral_storage"),
				resource.TestCheckNoResourceAttr("chalk_telemetry.test", "customer_aggregator.replicas"),
				resource.TestCheckResourceAttr("chalk_telemetry.test", "vector_statsd.listen_on_standard_udp_port", "false"),
				func(*terraform.State) error {
					assert.ElementsMatch(t, []string{
						"aggregator.replicas", "aggregator.max_replicas",
						"customer_vector_aggregator.max_replicas",
						"customer_vector_aggregator.request.cpu", "customer_vector_aggregator.request.memory",
						"vector_statsd.listen_on_standard_udp_port",
					}, masks[len(masks)-1])
					return nil
				},
			)},
			{Config: config("v2", fmt.Sprintf(scaling, 10)), PlanOnly: true},
			// A single changed leaf is the only path written.
			{Config: config("v2", fmt.Sprintf(scaling, 12)), Check: resource.ComposeAggregateTestCheckFunc(
				uiValuesIntact(12),
				func(*terraform.State) error {
					assert.Equal(t, []string{"aggregator.max_replicas"}, masks[len(masks)-1])
					return nil
				},
			)},
			// Removing the blocks relinquishes ownership without an API call.
			{Config: config("v2", ""), Check: resource.ComposeAggregateTestCheckFunc(
				uiValuesIntact(12),
				resource.TestCheckNoResourceAttr("chalk_telemetry.test", "aggregator_scaling"),
				func(*terraform.State) error {
					assert.Len(t, masks, 3)
					return nil
				},
			)},
		},
	})
}

func TestTelemetryScalingReadKeepsUnownedNull(t *testing.T) {
	t.Parallel()
	agg := &serverv1.AggregatorSpec{Replicas: proto.Int32(1), MaxReplicas: proto.Int32(10)}
	assert.True(t, aggregatorScalingFromProto(agg, types.ObjectNull(aggregatorScalingAttrTypes)).IsNull())

	prior := types.ObjectValueMust(aggregatorScalingAttrTypes, map[string]attr.Value{
		"replicas": types.Int32Null(), "max_replicas": types.Int32Value(4),
	})
	read := aggregatorScalingFromProto(agg, prior)
	assert.True(t, read.Attributes()["replicas"].IsNull())
	assert.Equal(t, types.Int32Value(10), read.Attributes()["max_replicas"])

	// A server with no customer aggregator still yields concrete, null leaves.
	cPrior := types.ObjectValueMust(customerAggregatorAttrTypes, map[string]attr.Value{
		"request": types.ObjectValueMust(customerAggregatorRequestAttrTypes, map[string]attr.Value{
			"cpu": types.StringValue("4"), "memory": types.StringNull(), "ephemeral_storage": types.StringNull(),
		}),
		"replicas": types.Int32Null(), "max_replicas": types.Int32Null(),
	})
	cRead := customerAggregatorFromProto(nil, cPrior)
	assert.True(t, cRead.Attributes()["request"].(types.Object).Attributes()["cpu"].IsNull())

	assert.True(t, vectorStatsdFromProto(nil, types.ObjectNull(vectorStatsdAttrTypes)).IsNull())
}
