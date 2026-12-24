package provider

import (
	"fmt"
	"strings"

	serverv1 "github.com/chalk-ai/chalk-go/gen/chalk/server/v1"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// Blocks in this file follow the victoria_metrics ownership model: only explicitly
// configured leaves are managed, each written with its own update-mask path. Attribute
// names match the proto field names, so one walk over the message serves every block,
// and TestTelemetryOwnedBlocksMatchProto fails when a name or type does not match.

var telemetryResourcesAttrTypes = map[string]attr.Type{
	"cpu":    types.StringType,
	"memory": types.StringType,
}

var victoriaMetricsAttrTypes = map[string]attr.Type{
	"storage_size":     types.StringType,
	"storage_replicas": types.Int32Type,
	"insert_replicas":  types.Int32Type,
	"auth_replicas":    types.Int32Type,
	"retention_period": types.StringType,
	"storage_class":    types.StringType,
	"limit":            types.ObjectType{AttrTypes: telemetryResourcesAttrTypes},
	"storage_limit":    types.ObjectType{AttrTypes: telemetryResourcesAttrTypes},
	"datadog_export":   types.ObjectType{AttrTypes: enabledAttrTypes},
}

var enabledAttrTypes = map[string]attr.Type{"enabled": types.BoolType}

var vectorStatsdAttrTypes = map[string]attr.Type{
	"listen_on_standard_udp_port": types.BoolType,
	"uds":                         types.ObjectType{AttrTypes: enabledAttrTypes},
}

var chalkDatadogExportAttrTypes = map[string]attr.Type{
	"logs":    types.BoolType,
	"traces":  types.BoolType,
	"metrics": types.BoolType,
}

var aiTraceExportAttrTypes = map[string]attr.Type{"disabled": types.BoolType}

type telemetryOwnedBlock struct {
	// path is the block's message in TelemetryDeploymentSpec, as an update-mask path.
	path string
	// names fixes the order in which mask paths are written.
	names     []string
	attrTypes map[string]attr.Type
	value     func(*TelemetryResourceModel) *types.Object
}

var telemetryOwnedBlocks = []telemetryOwnedBlock{
	{
		path: "victoria_metrics",
		names: []string{
			"storage_size", "storage_replicas", "insert_replicas", "auth_replicas",
			"retention_period", "storage_class", "limit", "storage_limit", "datadog_export",
		},
		attrTypes: victoriaMetricsAttrTypes,
		value:     func(m *TelemetryResourceModel) *types.Object { return &m.VictoriaMetrics },
	},
	{
		path:      "vector_statsd",
		names:     []string{"listen_on_standard_udp_port", "uds"},
		attrTypes: vectorStatsdAttrTypes,
		value:     func(m *TelemetryResourceModel) *types.Object { return &m.VectorStatsd },
	},
	{
		path:      "aggregator.export_to_chalk_datadog",
		names:     []string{"logs", "traces", "metrics"},
		attrTypes: chalkDatadogExportAttrTypes,
		value:     func(m *TelemetryResourceModel) *types.Object { return &m.ChalkDatadogExport },
	},
	{
		path:      "gpu_telemetry",
		names:     []string{"enabled"},
		attrTypes: enabledAttrTypes,
		value:     func(m *TelemetryResourceModel) *types.Object { return &m.GpuTelemetry },
	},
	{
		path:      "ingest_metrics",
		names:     []string{"enabled"},
		attrTypes: enabledAttrTypes,
		value:     func(m *TelemetryResourceModel) *types.Object { return &m.IngestMetrics },
	},
	{
		path:      "ai_trace_export",
		names:     []string{"disabled"},
		attrTypes: aiTraceExportAttrTypes,
		value:     func(m *TelemetryResourceModel) *types.Object { return &m.AiTraceExport },
	},
}

// applyTelemetryOwnedBlocks merges every configured leaf into spec. It runs after the
// other blocks are built, because export_to_chalk_datadog shares the aggregator message.
func applyTelemetryOwnedBlocks(data *TelemetryResourceModel, spec *serverv1.TelemetryDeploymentSpec) {
	for _, block := range telemetryOwnedBlocks {
		obj := *block.value(data)
		if !isKnown(obj) {
			continue
		}
		msg := spec.ProtoReflect()
		for name := range strings.SplitSeq(block.path, ".") {
			msg = msg.Mutable(protoField(msg.Descriptor(), name)).Message()
		}
		setOwnedLeaves(obj, msg)
	}
}

func setOwnedLeaves(obj types.Object, msg protoreflect.Message) {
	for name, value := range obj.Attributes() {
		if !isKnown(value) {
			continue
		}
		field := protoField(msg.Descriptor(), name)
		switch v := value.(type) {
		case types.Object:
			setOwnedLeaves(v, msg.Mutable(field).Message())
		case types.String:
			msg.Set(field, protoreflect.ValueOfString(v.ValueString()))
		case types.Int32:
			msg.Set(field, protoreflect.ValueOfInt32(v.ValueInt32()))
		case types.Bool:
			msg.Set(field, protoreflect.ValueOfBool(v.ValueBool()))
		default:
			panic(fmt.Sprintf("unsupported telemetry attribute type %T for %q", value, name))
		}
	}
}

// updateTelemetryOwnedBlocks refreshes the leaves that state already owns and leaves the
// rest null, so server defaults never appear as configuration drift.
func updateTelemetryOwnedBlocks(data *TelemetryResourceModel, spec *serverv1.TelemetryDeploymentSpec) {
	for _, block := range telemetryOwnedBlocks {
		value := block.value(data)
		msg := spec.ProtoReflect()
		for name := range strings.SplitSeq(block.path, ".") {
			// Get returns an empty, readable message when the field is unset.
			msg = msg.Get(protoField(msg.Descriptor(), name)).Message()
		}
		*value = readOwnedLeaves(block.attrTypes, msg, *value)
	}
}

func readOwnedLeaves(attrTypes map[string]attr.Type, msg protoreflect.Message, prior types.Object) types.Object {
	if !isKnown(prior) {
		return prior
	}
	values := make(map[string]attr.Value, len(attrTypes))
	for name, value := range prior.Attributes() {
		if value.IsNull() {
			values[name] = value
			continue
		}
		field := protoField(msg.Descriptor(), name)
		has := msg.Has(field)
		switch v := value.(type) {
		case types.Object:
			values[name] = readOwnedLeaves(attrTypes[name].(types.ObjectType).AttrTypes, msg.Get(field).Message(), v)
		case types.String:
			values[name] = types.StringNull()
			if has {
				values[name] = types.StringValue(msg.Get(field).String())
			}
		case types.Int32:
			values[name] = types.Int32Null()
			if has {
				values[name] = types.Int32Value(int32(msg.Get(field).Int()))
			}
		case types.Bool:
			values[name] = types.BoolNull()
			if has {
				values[name] = types.BoolValue(msg.Get(field).Bool())
			}
		default:
			panic(fmt.Sprintf("unsupported telemetry attribute type %T for %q", value, name))
		}
	}
	return types.ObjectValueMust(attrTypes, values)
}

// telemetryOwnedBlockMaskPaths masks only changed, configured leaves. Removing a leaf
// relinquishes it rather than clearing it.
func telemetryOwnedBlockMaskPaths(plan, state *TelemetryResourceModel) []string {
	var paths []string
	for _, block := range telemetryOwnedBlocks {
		planned, prior := *block.value(plan), *block.value(state)
		for _, name := range block.names {
			nested, ok := planned.Attributes()[name].(types.Object)
			if !ok {
				paths = append(paths, ownedLeafMaskPaths(planned, prior, block.path+".", name)...)
				continue
			}
			priorNested, _ := prior.Attributes()[name].(types.Object)
			paths = append(paths, ownedLeafMaskPaths(nested, priorNested, block.path+"."+name+".", "enabled", "cpu", "memory")...)
		}
	}
	return paths
}

func isKnown(value attr.Value) bool {
	return !value.IsNull() && !value.IsUnknown()
}

func protoField(message protoreflect.MessageDescriptor, name string) protoreflect.FieldDescriptor {
	field := message.Fields().ByName(protoreflect.Name(name))
	if field == nil {
		panic(fmt.Sprintf("%s has no field %q", message.FullName(), name))
	}
	return field
}

func ownedStringAttribute(description string) schema.StringAttribute {
	return schema.StringAttribute{
		MarkdownDescription: description,
		Optional:            true,
		Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
	}
}

func ownedBoolAttribute(description string) schema.BoolAttribute {
	return schema.BoolAttribute{MarkdownDescription: description, Optional: true}
}

func ownedBlock(description string, attributes map[string]schema.Attribute) schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{
		MarkdownDescription: description + ownedLeavesNote,
		Optional:            true,
		Attributes:          attributes,
	}
}

func telemetryLimitAttribute(description string) schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{
		MarkdownDescription: description,
		Optional:            true,
		Attributes: map[string]schema.Attribute{
			"cpu":    ownedStringAttribute("CPU limit, for example `2`."),
			"memory": ownedStringAttribute("Memory limit, for example `4Gi`."),
		},
	}
}

func vectorStatsdSchema() schema.SingleNestedAttribute {
	return ownedBlock("Vector StatsD collection settings.", map[string]schema.Attribute{
		"listen_on_standard_udp_port": ownedBoolAttribute("Also listen for StatsD UDP packets on the standard port 8125, in addition to the primary listener (port 8127 by default). Set to `false` when another agent on the node, such as the Datadog agent, already binds 8125."),
		"uds": schema.SingleNestedAttribute{
			MarkdownDescription: "StatsD over a Unix domain socket.",
			Optional:            true,
			Attributes: map[string]schema.Attribute{
				"enabled": ownedBoolAttribute("Whether the collector listens on the socket. Set to `false` on clusters that do not allow pods to use the host PID namespace."),
			},
		},
	})
}

func chalkDatadogExportSchema() schema.SingleNestedAttribute {
	return ownedBlock("What the telemetry aggregator sends to Chalk's Datadog account (Vector runtime). Set all three to `false` to keep telemetry inside the cluster.", map[string]schema.Attribute{
		"logs":    ownedBoolAttribute("Send logs. The server defaults to `false`."),
		"traces":  ownedBoolAttribute("Send traces. The server defaults to `false`."),
		"metrics": ownedBoolAttribute("Send metrics. The server defaults to `true`. `victoria_metrics.datadog_export` is a separate metrics export."),
	})
}

func gpuTelemetrySchema() schema.SingleNestedAttribute {
	return ownedBlock("GPU metrics collection.", map[string]schema.Attribute{
		"enabled": ownedBoolAttribute("Whether to deploy the GPU metrics daemonset. The server defaults to `true`."),
	})
}

func ingestMetricsSchema() schema.SingleNestedAttribute {
	return ownedBlock("Metrics about telemetry ingestion.", map[string]schema.Attribute{
		"enabled": ownedBoolAttribute("Whether to deploy the ingest metrics workload. The server defaults to `true`."),
	})
}

func aiTraceExportSchema() schema.SingleNestedAttribute {
	return ownedBlock("Dedicated writer for AI traces, which needs cluster background persistence.", map[string]schema.Attribute{
		"disabled": ownedBoolAttribute("Set to `true` to turn the dedicated writer off and keep AI spans on the ordinary trace path. The server defaults to `false`."),
	})
}
