package provider

import (
	"github.com/hashicorp/terraform-plugin-framework-validators/int32validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

func victoriaMetricsSchema() schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{
		MarkdownDescription: "VictoriaMetrics storage, sizing and export. Only explicitly configured fields are managed. Omitting a field or removing this object leaves the server's existing settings unchanged. At least one field must be set.",
		Optional:            true,
		Attributes: map[string]schema.Attribute{
			"storage_size": schema.StringAttribute{
				MarkdownDescription: "Persistent volume size per vmstorage replica, for example `1Ti`. Existing volumes can only grow.",
				Optional:            true,
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
					stringvalidator.AtLeastOneOf(
						path.MatchRelative().AtParent().AtName("storage_replicas"),
						path.MatchRelative().AtParent().AtName("insert_replicas"),
						path.MatchRelative().AtParent().AtName("auth_replicas"),
						path.MatchRelative().AtParent().AtName("retention_period"),
						path.MatchRelative().AtParent().AtName("storage_class"),
						path.MatchRelative().AtParent().AtName("limit"),
						path.MatchRelative().AtParent().AtName("storage_limit"),
						path.MatchRelative().AtParent().AtName("datadog_export"),
					),
				},
			},
			"storage_replicas": schema.Int32Attribute{
				MarkdownDescription: "Number of vmstorage replicas. Increasing this shards new data across the replicas without rebalancing historical data. Decreasing the count is not supported.",
				Optional:            true,
				Validators:          []validator.Int32{int32validator.AtLeast(1)},
			},
			"insert_replicas": schema.Int32Attribute{
				MarkdownDescription: "Number of vminsert replicas.",
				Optional:            true,
				Validators:          []validator.Int32{int32validator.AtLeast(1)},
			},
			"auth_replicas": schema.Int32Attribute{
				MarkdownDescription: "Number of vmauth replicas.",
				Optional:            true,
				Validators:          []validator.Int32{int32validator.AtLeast(1)},
			},
			"retention_period": ownedStringAttribute("How long metrics are kept, for example `30d`. The server defaults to `30d`."),
			"storage_class":    ownedStringAttribute("Storage class of the vmstorage volumes. It is fixed when VictoriaMetrics is created: the server rejects a later change."),
			"limit":            telemetryLimitAttribute("Resource limits for every VictoriaMetrics pod. `storage_limit` takes precedence for vmstorage."),
			"storage_limit":    telemetryLimitAttribute("Resource limits for the vmstorage pods. Unset fields use `limit`."),
			"datadog_export": schema.SingleNestedAttribute{
				MarkdownDescription: "Export of selected metrics from VictoriaMetrics to Chalk's Datadog account.",
				Optional:            true,
				Attributes: map[string]schema.Attribute{
					"enabled": ownedBoolAttribute("Whether to deploy the exporter. The server defaults to `true`."),
				},
			},
		},
	}
}
