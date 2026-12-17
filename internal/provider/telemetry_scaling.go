package provider

import (
	"context"
	"maps"

	serverv1 "github.com/chalk-ai/chalk-go/gen/chalk/server/v1"
	"github.com/hashicorp/terraform-plugin-framework-validators/int32validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
)

// The objects in this file follow the victoria_metrics ownership model: only
// explicitly configured leaves are managed. Omitting a leaf, or the whole object,
// leaves the server's value unchanged, and each configured leaf is written with
// its own update-mask path so settings made by other clients survive.

var aggregatorScalingAttrTypes = map[string]attr.Type{
	"replicas":     types.Int32Type,
	"max_replicas": types.Int32Type,
}

var customerAggregatorRequestAttrTypes = map[string]attr.Type{
	"cpu":               types.StringType,
	"memory":            types.StringType,
	"ephemeral_storage": types.StringType,
}

var customerAggregatorAttrTypes = map[string]attr.Type{
	"request":      types.ObjectType{AttrTypes: customerAggregatorRequestAttrTypes},
	"replicas":     types.Int32Type,
	"max_replicas": types.Int32Type,
}

var vectorStatsdAttrTypes = map[string]attr.Type{
	"listen_on_standard_udp_port": types.BoolType,
}

type aggregatorScalingModel struct {
	Replicas    types.Int32 `tfsdk:"replicas"`
	MaxReplicas types.Int32 `tfsdk:"max_replicas"`
}

type customerAggregatorRequestModel struct {
	CPU              types.String `tfsdk:"cpu"`
	Memory           types.String `tfsdk:"memory"`
	EphemeralStorage types.String `tfsdk:"ephemeral_storage"`
}

type customerAggregatorModel struct {
	Request     types.Object `tfsdk:"request"`
	Replicas    types.Int32  `tfsdk:"replicas"`
	MaxReplicas types.Int32  `tfsdk:"max_replicas"`
}

type vectorStatsdModel struct {
	ListenOnStandardUdpPort types.Bool `tfsdk:"listen_on_standard_udp_port"`
}

const ownedLeavesNote = " Only explicitly configured fields are managed. Omitting a field or removing this object leaves the server's existing settings unchanged."

func replicasAttribute(description string) schema.Int32Attribute {
	return schema.Int32Attribute{
		MarkdownDescription: description,
		Optional:            true,
		Validators:          []validator.Int32{int32validator.AtLeast(1)},
	}
}

func aggregatorScalingSchema() schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{
		MarkdownDescription: "Telemetry aggregator replica count and CPU-based autoscaling (Vector runtime)." + ownedLeavesNote,
		Optional:            true,
		Attributes: map[string]schema.Attribute{
			"replicas":     replicasAttribute("Desired aggregator replicas. When `max_replicas` is set, this is the autoscaling lower bound. The server defaults to 1."),
			"max_replicas": replicasAttribute("Upper bound for CPU-based horizontal autoscaling. When unset on the server, `replicas` is a fixed count and no autoscaler is deployed."),
		},
	}
}

func customerAggregatorSchema() schema.SingleNestedAttribute {
	leaf := func(description string) schema.StringAttribute {
		return schema.StringAttribute{
			MarkdownDescription: description,
			Optional:            true,
			Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
		}
	}
	return schema.SingleNestedAttribute{
		MarkdownDescription: "Sizing and autoscaling for the customer Vector aggregator, which runs the destinations in `exporters`." + ownedLeavesNote,
		Optional:            true,
		Attributes: map[string]schema.Attribute{
			"request": schema.SingleNestedAttribute{
				MarkdownDescription: "Resource requests for the customer aggregator. The server defaults to 4 CPU and 8Gi memory.",
				Optional:            true,
				Attributes: map[string]schema.Attribute{
					"cpu":               leaf("CPU request, for example `4`."),
					"memory":            leaf("Memory request, for example `8Gi`."),
					"ephemeral_storage": leaf("Ephemeral storage request, for example `8Gi`."),
				},
			},
			"replicas":     replicasAttribute("Desired customer aggregator replicas. When `max_replicas` is set, this is the autoscaling lower bound. The server defaults to 1."),
			"max_replicas": replicasAttribute("Upper bound for CPU-based horizontal autoscaling. When unset on the server, `replicas` is a fixed count and no autoscaler is deployed."),
		},
	}
}

func vectorStatsdSchema() schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{
		MarkdownDescription: "Vector StatsD collection settings." + ownedLeavesNote,
		Optional:            true,
		Attributes: map[string]schema.Attribute{
			"listen_on_standard_udp_port": schema.BoolAttribute{
				MarkdownDescription: "Also listen for StatsD UDP packets on the standard port 8125, in addition to the primary listener (port 8127 by default). Set to `false` when another agent on the node, such as the Datadog agent, already binds 8125.",
				Optional:            true,
			},
		},
	}
}

// applyTelemetryScalingToSpec merges the configured leaves into spec. It runs after
// buildTelemetryDeploymentSpec has populated aggregator and exporter settings, so the
// leaves share their messages with those blocks.
func applyTelemetryScalingToSpec(ctx context.Context, data *TelemetryResourceModel, spec *serverv1.TelemetryDeploymentSpec, diags *diag.Diagnostics) {
	if spec == nil {
		return
	}
	if obj := data.AggregatorScaling; !obj.IsNull() && !obj.IsUnknown() {
		var m aggregatorScalingModel
		diags.Append(obj.As(ctx, &m, basetypes.ObjectAsOptions{})...)
		if diags.HasError() {
			return
		}
		if spec.Aggregator == nil {
			spec.Aggregator = &serverv1.AggregatorSpec{}
		}
		spec.Aggregator.Replicas = m.Replicas.ValueInt32Pointer()
		spec.Aggregator.MaxReplicas = m.MaxReplicas.ValueInt32Pointer()
	}
	if obj := data.CustomerAggregator; !obj.IsNull() && !obj.IsUnknown() {
		var m customerAggregatorModel
		diags.Append(obj.As(ctx, &m, basetypes.ObjectAsOptions{})...)
		if diags.HasError() {
			return
		}
		if spec.CustomerVectorAggregator == nil {
			spec.CustomerVectorAggregator = &serverv1.CustomerVectorAggregatorConfig{}
		}
		cva := spec.CustomerVectorAggregator
		cva.Replicas = m.Replicas.ValueInt32Pointer()
		cva.MaxReplicas = m.MaxReplicas.ValueInt32Pointer()
		if !m.Request.IsNull() && !m.Request.IsUnknown() {
			var r customerAggregatorRequestModel
			diags.Append(m.Request.As(ctx, &r, basetypes.ObjectAsOptions{})...)
			if diags.HasError() {
				return
			}
			cva.Request = &serverv1.KubeResourceConfig{
				Cpu:              r.CPU.ValueString(),
				Memory:           r.Memory.ValueString(),
				EphemeralStorage: r.EphemeralStorage.ValueString(),
			}
		}
	}
	if obj := data.VectorStatsd; !obj.IsNull() && !obj.IsUnknown() {
		var m vectorStatsdModel
		diags.Append(obj.As(ctx, &m, basetypes.ObjectAsOptions{})...)
		if diags.HasError() {
			return
		}
		if spec.VectorStatsd == nil {
			spec.VectorStatsd = &serverv1.VectorStatsdSpec{}
		}
		spec.VectorStatsd.ListenOnStandardUdpPort = m.ListenOnStandardUdpPort.ValueBoolPointer()
	}
}

// keepUnownedNull copies server values into the attributes prior state owns and
// leaves the rest null, so server defaults never appear as configuration drift.
func keepUnownedNull(attrTypes map[string]attr.Type, server map[string]attr.Value, prior types.Object) types.Object {
	if prior.IsNull() || prior.IsUnknown() {
		return prior
	}
	values := make(map[string]attr.Value, len(server))
	maps.Copy(values, server)
	for name, value := range prior.Attributes() {
		if value.IsNull() {
			values[name] = value
		}
	}
	return types.ObjectValueMust(attrTypes, values)
}

func aggregatorScalingFromProto(p *serverv1.AggregatorSpec, prior types.Object) types.Object {
	var replicas, maxReplicas *int32
	if p != nil {
		replicas, maxReplicas = p.Replicas, p.MaxReplicas
	}
	return keepUnownedNull(aggregatorScalingAttrTypes, map[string]attr.Value{
		"replicas":     types.Int32PointerValue(replicas),
		"max_replicas": types.Int32PointerValue(maxReplicas),
	}, prior)
}

func customerAggregatorFromProto(p *serverv1.CustomerVectorAggregatorConfig, prior types.Object) types.Object {
	if prior.IsNull() || prior.IsUnknown() {
		return prior
	}
	request := types.ObjectNull(customerAggregatorRequestAttrTypes)
	if priorRequest, ok := prior.Attributes()["request"].(types.Object); ok {
		rc := p.GetRequest()
		request = keepUnownedNull(customerAggregatorRequestAttrTypes, map[string]attr.Value{
			"cpu":               optionalStringValue(rc.GetCpu()),
			"memory":            optionalStringValue(rc.GetMemory()),
			"ephemeral_storage": optionalStringValue(rc.GetEphemeralStorage()),
		}, priorRequest)
	}
	var replicas, maxReplicas *int32
	if p != nil {
		replicas, maxReplicas = p.Replicas, p.MaxReplicas
	}
	return keepUnownedNull(customerAggregatorAttrTypes, map[string]attr.Value{
		"request":      request,
		"replicas":     types.Int32PointerValue(replicas),
		"max_replicas": types.Int32PointerValue(maxReplicas),
	}, prior)
}

func vectorStatsdFromProto(p *serverv1.VectorStatsdSpec, prior types.Object) types.Object {
	var listen *bool
	if p != nil {
		listen = p.ListenOnStandardUdpPort
	}
	return keepUnownedNull(vectorStatsdAttrTypes, map[string]attr.Value{
		"listen_on_standard_udp_port": types.BoolPointerValue(listen),
	}, prior)
}

// ownedLeafMaskPaths returns prefix+name for every configured leaf of plan that
// differs from state. Removing a leaf relinquishes it rather than clearing it.
func ownedLeafMaskPaths(plan, state types.Object, prefix string, names ...string) []string {
	if plan.IsNull() || plan.IsUnknown() {
		return nil
	}
	var prior map[string]attr.Value
	if !state.IsNull() && !state.IsUnknown() {
		prior = state.Attributes()
	}
	var paths []string
	for _, name := range names {
		value := plan.Attributes()[name]
		if value == nil || value.IsNull() || value.IsUnknown() {
			continue
		}
		if p, ok := prior[name]; ok && value.Equal(p) {
			continue
		}
		paths = append(paths, prefix+name)
	}
	return paths
}

func telemetryScalingMaskPaths(plan, state *TelemetryResourceModel) []string {
	var paths []string
	paths = append(paths, ownedLeafMaskPaths(plan.AggregatorScaling, state.AggregatorScaling, "aggregator.", "replicas", "max_replicas")...)
	paths = append(paths, ownedLeafMaskPaths(plan.CustomerAggregator, state.CustomerAggregator, "customer_vector_aggregator.", "replicas", "max_replicas")...)
	if !plan.CustomerAggregator.IsNull() && !plan.CustomerAggregator.IsUnknown() {
		planRequest, _ := plan.CustomerAggregator.Attributes()["request"].(types.Object)
		stateRequest := types.ObjectNull(customerAggregatorRequestAttrTypes)
		if !state.CustomerAggregator.IsNull() && !state.CustomerAggregator.IsUnknown() {
			if r, ok := state.CustomerAggregator.Attributes()["request"].(types.Object); ok {
				stateRequest = r
			}
		}
		paths = append(paths, ownedLeafMaskPaths(planRequest, stateRequest, "customer_vector_aggregator.request.", "cpu", "memory", "ephemeral_storage")...)
	}
	paths = append(paths, ownedLeafMaskPaths(plan.VectorStatsd, state.VectorStatsd, "vector_statsd.", "listen_on_standard_udp_port")...)
	return paths
}
