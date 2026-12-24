package provider

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	serverv1 "github.com/chalk-ai/chalk-go/gen/chalk/server/v1"
	"github.com/chalk-ai/chalk-go/testserver"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	fwresource "github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
)

// The owned blocks are matched to the API by name at run time, so check every name and
// type here, along with the schema and the list that orders the update mask.
func TestTelemetryOwnedBlocksMatchProto(t *testing.T) {
	t.Parallel()
	var check func(attrTypes map[string]attr.Type, message protoreflect.MessageDescriptor)
	check = func(attrTypes map[string]attr.Type, message protoreflect.MessageDescriptor) {
		for name, attrType := range attrTypes {
			field := message.Fields().ByName(protoreflect.Name(name))
			require.NotNil(t, field, "%s has no field %q", message.FullName(), name)
			switch typed := attrType.(type) {
			case types.ObjectType:
				require.Equal(t, protoreflect.MessageKind, field.Kind(), name)
				check(typed.AttrTypes, field.Message())
			default:
				want := map[attr.Type]protoreflect.Kind{
					types.StringType: protoreflect.StringKind,
					types.Int32Type:  protoreflect.Int32Kind,
					types.BoolType:   protoreflect.BoolKind,
				}[attrType]
				require.Equal(t, want, field.Kind(), "%s.%s", message.FullName(), name)
			}
		}
	}
	var schemaResp fwresource.SchemaResponse
	NewTelemetryResource().Schema(context.Background(), fwresource.SchemaRequest{}, &schemaResp)
	var model TelemetryResourceModel
	require.False(t, schemaResp.Schema.ValidateImplementation(context.Background()).HasError())

	for _, block := range telemetryOwnedBlocks {
		message := (&serverv1.TelemetryDeploymentSpec{}).ProtoReflect().Descriptor()
		for name := range strings.SplitSeq(block.path, ".") {
			message = message.Fields().ByName(protoreflect.Name(name)).Message()
		}
		check(block.attrTypes, message)
		names := make([]string, 0, len(block.attrTypes))
		for name := range block.attrTypes {
			names = append(names, name)
		}
		assert.ElementsMatch(t, names, block.names, block.path)
		require.NotNil(t, block.value(&model))
	}
}

// A self-hosted cluster without a route to ClickHouse and with nothing sent outside it.
const selfHostedTelemetry = `
  namespace         = "chalk-telemetry"
  runtime           = "vector"
  dns_name_override = "clickhouse.chalk-telemetry.svc.cluster.local:8123"
  clickhouse_deployment_spec = {
    version         = "unused"
    serve_over_http = true
    request         = { cpu = "2", memory = "16Gi" }
    storage         = { storage = %q, storage_class_name = "fast" }
  }
  victoria_metrics = {
    retention_period = %q
    storage_size     = "200Gi"
    storage_class    = "fast"
    limit            = { cpu = "1", memory = "2Gi" }
    storage_limit    = { cpu = "2", memory = "4Gi" }
    datadog_export   = { enabled = false }
  }
  otel_collector_spec = { version = "v1" }
  aggregator_spec = {
    image_version = "v1"
    request       = { cpu = "1", memory = "2Gi" }
  }
  chalk_datadog_export = { logs = false, traces = false, metrics = false }
  vector_statsd        = { uds = { enabled = false } }
  gpu_telemetry        = { enabled = false }
  ingest_metrics       = { enabled = false }
  ai_trace_export      = { disabled = true }
`

const selfHostedTelemetryJSON = `{
  "namespace": "chalk-telemetry",
  "telemetry_runtime": "TELEMETRY_RUNTIME_VECTOR",
  "dns_name_override": "clickhouse.chalk-telemetry.svc.cluster.local:8123",
  "click_house": {
    "click_house_version": "unused",
    "serve_over_http": true,
    "request": {"cpu": "2", "memory": "16Gi"},
    "storage": {"storage": "200Gi", "storage_class_name": "fast"}
  },
  "victoria_metrics": {
    "retention_period": "30d",
    "storage_size": "200Gi",
    "storage_class": "fast",
    "limit": {"cpu": "1", "memory": "2Gi"},
    "storage_limit": {"cpu": "2", "memory": "4Gi"},
    "datadog_export": {"enabled": false}
  },
  "otel": {"otel_collector_version": "v1"},
  "aggregator": {
    "image_version": "v1",
    "request": {"cpu": "1", "memory": "2Gi"},
    "export_to_chalk_datadog": {"logs": false, "traces": false, "metrics": false}
  },
  "vector_statsd": {"uds": {"enabled": false}},
  "gpu_telemetry": {"enabled": false},
  "ingest_metrics": {"enabled": false},
  "ai_trace_export": {"disabled": true}
}`

type telemetryFake struct {
	url     string
	current *serverv1.TelemetryDeploymentSpec
	masks   [][]string
}

// newTelemetryFake keeps the stored spec and applies update masks as the server does.
// outside changes the spec at creation, as another client would.
func newTelemetryFake(t *testing.T, outside func(*serverv1.TelemetryDeploymentSpec)) *telemetryFake {
	server := testserver.NewMockBuilderServer(t)
	t.Cleanup(server.Close)
	fake := &telemetryFake{url: server.URL}
	deployment := func() *serverv1.TelemetryDeployment {
		return &serverv1.TelemetryDeployment{Id: "test-telemetry-id", ClusterId: "test-cluster-id", Spec: proto.Clone(fake.current).(*serverv1.TelemetryDeploymentSpec)}
	}
	server.OnCreateTelemetryDeployment().WithBehavior(func(req proto.Message) (proto.Message, error) {
		fake.current = proto.Clone(req.(*serverv1.CreateTelemetryDeploymentRequest).Spec).(*serverv1.TelemetryDeploymentSpec)
		if outside != nil {
			outside(fake.current)
		}
		return &serverv1.CreateTelemetryDeploymentResponse{TelemetryDeploymentId: "test-telemetry-id"}, nil
	})
	server.OnGetTelemetryDeployment().WithBehavior(func(proto.Message) (proto.Message, error) {
		return &serverv1.GetTelemetryDeploymentResponse{Deployment: deployment()}, nil
	})
	server.OnUpdateTelemetryDeployment().WithBehavior(func(req proto.Message) (proto.Message, error) {
		r := req.(*serverv1.UpdateTelemetryDeploymentRequest)
		_, err := fieldmaskpb.New(&serverv1.TelemetryDeploymentSpec{}, r.UpdateMask.Paths...)
		require.NoError(t, err)
		fake.masks = append(fake.masks, r.UpdateMask.Paths)
		overwriteMasked(t, r.Spec, fake.current, r.UpdateMask.Paths)
		return &serverv1.UpdateTelemetryDeploymentResponse{Deployment: deployment()}, nil
	})
	server.OnDeleteTelemetryDeployment().Return(&serverv1.DeleteTelemetryDeploymentResponse{})
	return fake
}

func (f *telemetryFake) config(body string) string {
	return providerConfig(f.url) + fmt.Sprintf("resource \"chalk_telemetry\" \"test\" {\n  kube_cluster_id = \"test-cluster-id\"\n%s\n}\n", body)
}

func TestTelemetryResourceSelfHosted(t *testing.T) {
	t.Parallel()
	fake := newTelemetryFake(t, nil)
	want := &serverv1.TelemetryDeploymentSpec{}
	require.NoError(t, protojson.Unmarshal([]byte(selfHostedTelemetryJSON), want))
	matches := func(*terraform.State) error {
		assert.True(t, proto.Equal(want, fake.current), "want %v\ngot  %v", want, fake.current)
		return nil
	}
	original := fake.config(fmt.Sprintf(selfHostedTelemetry, "200Gi", "30d"))

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories(),
		Steps: []resource.TestStep{
			{Config: original, Check: matches},
			{Config: original, PlanOnly: true},
			// An edit writes only the changed leaves.
			{Config: fake.config(fmt.Sprintf(selfHostedTelemetry, "300Gi", "60d")), Check: func(*terraform.State) error {
				assert.Equal(t, [][]string{{"click_house.storage", "victoria_metrics.retention_period"}}, fake.masks)
				assert.Equal(t, "300Gi", fake.current.GetClickHouse().GetStorage().GetStorage())
				assert.Equal(t, "60d", fake.current.GetVictoriaMetrics().GetRetentionPeriod())
				assert.True(t, fake.current.GetClickHouse().GetServeOverHttp())
				return nil
			}},
			// A change made outside Terraform is corrected.
			{PreConfig: func() { fake.current.GpuTelemetry.Enabled = new(true) },
				Config: fake.config(fmt.Sprintf(selfHostedTelemetry, "300Gi", "60d")), Check: func(*terraform.State) error {
					assert.Equal(t, []string{"gpu_telemetry.enabled"}, fake.masks[len(fake.masks)-1])
					assert.False(t, fake.current.GetGpuTelemetry().GetEnabled())
					return nil
				}},
		},
	})
}

// A deployment created outside Terraform plans no change until a setting is configured,
// adopting it with matching values changes nothing on the server, and dropping the
// settings again leaves them in place.
func TestTelemetryResourceSelfHostedAdoption(t *testing.T) {
	t.Parallel()
	fake := newTelemetryFake(t, func(spec *serverv1.TelemetryDeploymentSpec) {
		created := &serverv1.TelemetryDeploymentSpec{}
		require.NoError(t, protojson.Unmarshal([]byte(selfHostedTelemetryJSON), created))
		created.ClickHouse.ChalkMachineType = new("medium")
		created.VictoriaMetrics.InsertReplicas = proto.Int32(2)
		proto.Merge(spec, created)
	})
	var before *serverv1.TelemetryDeploymentSpec
	unchanged := func(*terraform.State) error {
		assert.True(t, proto.Equal(before, fake.current), "want %v\ngot  %v", before, fake.current)
		return nil
	}
	const bare = "  namespace = \"chalk-telemetry\"\n  runtime = \"vector\""
	adopted := fake.config(fmt.Sprintf(selfHostedTelemetry, "200Gi", "30d"))

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories(),
		Steps: []resource.TestStep{
			{Config: fake.config(bare), Check: func(*terraform.State) error {
				before = proto.Clone(fake.current).(*serverv1.TelemetryDeploymentSpec)
				return nil
			}},
			{Config: fake.config(bare), PlanOnly: true},
			{Config: adopted, Check: resource.ComposeAggregateTestCheckFunc(unchanged, func(*terraform.State) error {
				require.Len(t, fake.masks, 1)
				for _, path := range []string{"dns_name_override", "click_house.serve_over_http", "victoria_metrics.storage_limit.cpu", "aggregator.export_to_chalk_datadog.metrics", "vector_statsd.uds.enabled", "ai_trace_export.disabled"} {
					assert.True(t, slices.Contains(fake.masks[0], path), path)
				}
				return nil
			})},
			{Config: adopted, PlanOnly: true},
			{Config: fake.config(bare), Check: resource.ComposeAggregateTestCheckFunc(unchanged,
				resource.TestCheckNoResourceAttr("chalk_telemetry.test", "gpu_telemetry"),
				resource.TestCheckNoResourceAttr("chalk_telemetry.test", "dns_name_override"),
			)},
		},
	})
}

// Editing ClickHouse must not reset settings this resource does not model.
func TestTelemetryResourceClickhouseEditKeepsUnmodelledSettings(t *testing.T) {
	t.Parallel()
	fake := newTelemetryFake(t, func(spec *serverv1.TelemetryDeploymentSpec) {
		spec.ClickHouse.ChalkMachineType = new("medium")
		spec.ClickHouse.InstanceType = new("m5.xlarge")
		spec.ClickHouse.ServeOverHttp = new(true)
	})
	body := `  clickhouse_deployment_spec = { version = "unused", storage = { storage = %q } }`
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories(),
		Steps: []resource.TestStep{
			{Config: fake.config(fmt.Sprintf(body, "100Gi"))},
			{Config: fake.config(fmt.Sprintf(body, "100Gi")), PlanOnly: true},
			{Config: fake.config(fmt.Sprintf(body, "200Gi")), Check: func(*terraform.State) error {
				assert.Equal(t, [][]string{{"click_house.storage"}}, fake.masks)
				assert.Equal(t, "medium", fake.current.GetClickHouse().GetChalkMachineType())
				assert.Equal(t, "m5.xlarge", fake.current.GetClickHouse().GetInstanceType())
				assert.True(t, fake.current.GetClickHouse().GetServeOverHttp())
				return nil
			}},
		},
	})
}
