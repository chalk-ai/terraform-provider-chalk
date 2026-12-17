package provider

import (
	"context"
	"fmt"
	"regexp"

	"connectrpc.com/connect"
	serverv1 "github.com/chalk-ai/chalk-go/gen/chalk/server/v1"
	"github.com/chalk-ai/terraform-provider-chalk/client"
	"github.com/hashicorp/terraform-plugin-framework-validators/resourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
)

var (
	_ resource.Resource                     = &UnmanagedEnvironmentURLsResource{}
	_ resource.ResourceWithConfigValidators = &UnmanagedEnvironmentURLsResource{}
	_ resource.ResourceWithImportState      = &UnmanagedEnvironmentURLsResource{}
)

var httpURLPattern = regexp.MustCompile(`^https?://[^\s/]+`)

func NewUnmanagedEnvironmentURLsResource() resource.Resource {
	return &UnmanagedEnvironmentURLsResource{}
}

type UnmanagedEnvironmentURLsResource struct {
	client *client.Manager
}

type UnmanagedEnvironmentURLsResourceModel struct {
	EnvironmentID types.String `tfsdk:"environment_id"`
	ServiceURL    types.String `tfsdk:"service_url"`
	BranchURL     types.String `tfsdk:"branch_url"`
}

func (r *UnmanagedEnvironmentURLsResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_unmanaged_environment_urls"
}

func (r *UnmanagedEnvironmentURLsResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	urlValidators := []validator.String{
		stringvalidator.RegexMatches(httpURLPattern, "must be a URL starting with http:// or https://"),
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "Sets the URLs the Chalk API server uses to reach an unmanaged environment's engine and branch server. " +
			"Use this resource when the URLs contain the environment ID, which isn't known until `chalk_unmanaged_environment` is created.\n\n" +
			"Destroying this resource clears `branch_url` but leaves `service_url` in place, because the API can't clear it.",
		Attributes: map[string]schema.Attribute{
			"environment_id": schema.StringAttribute{
				MarkdownDescription: "The ID of the unmanaged environment.",
				Required:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"service_url": schema.StringAttribute{
				MarkdownDescription: "The URL of the engine. Don't also set `service_url` on `chalk_unmanaged_environment`. Removing this attribute leaves the current URL in place.",
				Optional:            true,
				Validators:          urlValidators,
			},
			"branch_url": schema.StringAttribute{
				MarkdownDescription: "The URL of the branch server. When unset, branch requests go to the engine URL.",
				Optional:            true,
				Validators:          urlValidators,
			},
		},
	}
}

func (r *UnmanagedEnvironmentURLsResource) ConfigValidators(_ context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{
		resourcevalidator.AtLeastOneOf(path.MatchRoot("service_url"), path.MatchRoot("branch_url")),
	}
}

func (r *UnmanagedEnvironmentURLsResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}

	client, ok := req.ProviderData.(*client.Manager)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Resource Configure Type",
			fmt.Sprintf("Expected *client.Manager, got: %T. Please report this issue to the provider developers.", req.ProviderData),
		)
		return
	}

	r.client = client
}

func (r *UnmanagedEnvironmentURLsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan UnmanagedEnvironmentURLsResourceModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	environmentID := plan.EnvironmentID.ValueString()
	tc := r.client.NewTeamClient(ctx, environmentID)
	envResp, err := tc.GetEnv(ctx, connect.NewRequest(&serverv1.GetEnvRequest{}))
	if err != nil {
		resp.Diagnostics.AddError(
			"Error Reading Chalk Environment",
			fmt.Sprintf("Could not read environment %s: %v", environmentID, err),
		)
		return
	}
	if envResp.Msg.GetEnvironment().GetManaged() {
		resp.Diagnostics.AddError(
			"Environment Type Mismatch",
			fmt.Sprintf("Environment %s is a managed environment; Chalk sets its URLs.", environmentID),
		)
		return
	}

	update := environmentURLsUpdateRequest(plan, UnmanagedEnvironmentURLsResourceModel{})
	if _, err := tc.UpdateEnvironment(ctx, connect.NewRequest(update)); err != nil {
		resp.Diagnostics.AddError(
			"Error Setting Chalk Environment URLs",
			fmt.Sprintf("Could not set URLs for environment %s: %v", environmentID, err),
		)
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *UnmanagedEnvironmentURLsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data UnmanagedEnvironmentURLsResourceModel

	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	environmentID := data.EnvironmentID.ValueString()
	tc := r.client.NewTeamClient(ctx, environmentID)
	envResp, err := tc.GetEnv(ctx, connect.NewRequest(&serverv1.GetEnvRequest{}))
	if err != nil {
		if connect.CodeOf(err) == connect.CodeNotFound {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError(
			"Error Reading Chalk Environment",
			fmt.Sprintf("Could not read environment %s: %v", environmentID, err),
		)
		return
	}

	env := envResp.Msg.GetEnvironment()
	// Only track URLs this resource manages. After an import neither is known yet, so read both.
	imported := data.ServiceURL.IsNull() && data.BranchURL.IsNull()
	if imported || !data.ServiceURL.IsNull() {
		data.ServiceURL = nonEmptyStringValue(env.GetServiceUrl())
	}
	if imported || !data.BranchURL.IsNull() {
		data.BranchURL = nonEmptyStringValue(env.GetBranchUrl())
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *UnmanagedEnvironmentURLsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state UnmanagedEnvironmentURLsResourceModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if update := environmentURLsUpdateRequest(plan, state); len(update.UpdateMask.Paths) > 0 {
		tc := r.client.NewTeamClient(ctx, update.Id)
		if _, err := tc.UpdateEnvironment(ctx, connect.NewRequest(update)); err != nil {
			resp.Diagnostics.AddError(
				"Error Updating Chalk Environment URLs",
				fmt.Sprintf("Could not update URLs for environment %s: %v", update.Id, err),
			)
			return
		}
	}
	if plan.ServiceURL.IsNull() && !state.ServiceURL.IsNull() {
		resp.Diagnostics.AddWarning(serviceURLRetainedWarning(state))
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *UnmanagedEnvironmentURLsResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state UnmanagedEnvironmentURLsResourceModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	update := environmentURLsUpdateRequest(UnmanagedEnvironmentURLsResourceModel{EnvironmentID: state.EnvironmentID}, state)
	if len(update.UpdateMask.Paths) > 0 {
		tc := r.client.NewTeamClient(ctx, update.Id)
		if _, err := tc.UpdateEnvironment(ctx, connect.NewRequest(update)); err != nil {
			if connect.CodeOf(err) == connect.CodeNotFound {
				return
			}
			resp.Diagnostics.AddError(
				"Error Clearing Chalk Environment URLs",
				fmt.Sprintf("Could not clear the branch URL of environment %s: %v", update.Id, err),
			)
			return
		}
	}
	if !state.ServiceURL.IsNull() {
		resp.Diagnostics.AddWarning(serviceURLRetainedWarning(state))
	}
}

func (r *UnmanagedEnvironmentURLsResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("environment_id"), req, resp)
}

// environmentURLsUpdateRequest builds an update with the URLs that differ between plan and state. It is
// a TeamService request because EnvironmentService rejects branch_url as output-only.
func environmentURLsUpdateRequest(plan, state UnmanagedEnvironmentURLsResourceModel) *serverv1.UpdateEnvironmentRequest {
	update := &serverv1.UpdateEnvironmentOperation{}
	var paths []string
	// The server stores an empty service_url as an explicit URL that overrides its default, so a
	// removed one is left in place. An empty branch_url means unset.
	if !plan.ServiceURL.IsNull() && !plan.ServiceURL.Equal(state.ServiceURL) {
		update.ServiceUrl = plan.ServiceURL.ValueStringPointer()
		paths = append(paths, "service_url")
	}
	if !plan.BranchURL.Equal(state.BranchURL) {
		branchURL := plan.BranchURL.ValueString()
		update.BranchUrl = &branchURL
		paths = append(paths, "branch_url")
	}
	return &serverv1.UpdateEnvironmentRequest{
		Id:         plan.EnvironmentID.ValueString(),
		Update:     update,
		UpdateMask: &fieldmaskpb.FieldMask{Paths: paths},
	}
}

func serviceURLRetainedWarning(state UnmanagedEnvironmentURLsResourceModel) (string, string) {
	return "Service URL Left in Place", fmt.Sprintf(
		"The API can't clear service_url, so environment %s still uses %s.",
		state.EnvironmentID.ValueString(),
		state.ServiceURL.ValueString(),
	)
}

func nonEmptyStringValue(value string) types.String {
	if value == "" {
		return types.StringNull()
	}
	return types.StringValue(value)
}
