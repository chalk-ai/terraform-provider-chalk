# Changelog

## Unreleased

## 1.8.0

* Add optional `request_certificate_common_name` to `chalk_cluster_gateway`, for private certificate authorities that reject certificate requests without a common name. Requires a Chalk API server that supports it.
* Update `chalk-go` and its generated protobuf module to `v1.3.41`.
* Add the settings a self-hosted cluster needs to `chalk_telemetry`, so a telemetry deployment no longer has to be created with the CLI. Like `victoria_metrics`, only explicitly configured fields are managed: omitting one leaves the live value unchanged.
  * `dns_name_override` and `clickhouse_deployment_spec.serve_over_http`, to reach ClickHouse at an in-cluster address instead of through the cluster gateway.
  * `victoria_metrics`: `retention_period`, `storage_class`, `limit`, `storage_limit` and `datadog_export`.
  * `chalk_datadog_export` (`logs`, `traces`, `metrics`), to control what is sent to Chalk's Datadog account.
  * `vector_statsd.uds`, `gpu_telemetry`, `ingest_metrics` and `ai_trace_export`, to turn off components the cluster does not support or use.
* `chalk_telemetry` updates to `clickhouse_deployment_spec` now mask only the fields that changed instead of replacing the whole message. Previously, changing any ClickHouse field reset server-side settings the block does not model, such as the Chalk machine type.
* Fix `chalk_service_token` planning a change on every run when `permissions` are listed in a different order than the server returns them.

## 1.7.0

* Add optional `environment_id` to `chalk_service_token`, so team-scoped provider credentials can create a token for a specific environment. Existing tokens are unaffected: the environment is read from the server on the next refresh, and setting `environment_id` to that value plans no change. Setting a different value creates a new token.
* `chalk_service_token` can be imported with `<environment_id>/<client_id>`, as well as `<client_id>`.
* Add Kerberos support to `chalk_unmanaged_cluster_background_persistence`: a `kerberos` block (keytab and `krb5.conf` secrets, or `realm` and `kdc_master`), plus `kafka.kerberos_principal` and `kafka.kerberos_service_name` for Kafka with `sasl_mechanism = "GSSAPI"`. Requires a Chalk API server that supports Kerberos for background persistence. Kerberos settings made outside Terraform now show up in the plan; previously, any update silently removed them.
* `kafka.offline_store_bus_upload_topic_id` and `kafka.offline_store_bus_streaming_write_topic_id` on `chalk_unmanaged_cluster_background_persistence` are now optional.
* Fix `chalk_unmanaged_cluster_background_persistence` failing with an unknown value after apply when the server returns no Kafka SASL secret.
* Add `iceberg.hms_hdfs` to `chalk_offline_store_connection` for Iceberg offline stores with a Hive Metastore catalog and HDFS storage, with optional Kerberos. Exactly one of `glue_s3` or `hms_hdfs` must be set. Requires a Chalk API server that supports Hive Metastore offline stores.
* Update `chalk-go` and its generated protobuf module to `v1.3.40`.

## 1.6.0

* Add optional `aggregator_scaling` (`replicas`, `max_replicas`), `customer_aggregator` (`request`, `replicas`, `max_replicas`) and `vector_statsd` (`listen_on_standard_udp_port`) to `chalk_telemetry`, so aggregator autoscaling, customer aggregator sizing and the StatsD standard-port listener can be managed in Terraform instead of the Chalk UI. Like `victoria_metrics`, only explicitly configured fields are managed: omitting a field leaves the live value unchanged, and removing a block relinquishes ownership without clearing it.
* `chalk_telemetry` updates to `otel_collector_spec` and `aggregator_spec` now mask only the fields those blocks model (`otel.otel_collector_version`, `otel.request`, `otel.limit`, `aggregator.image_version`, `aggregator.request`) instead of replacing the whole message. Previously, changing either block reset server-side settings it does not model, such as aggregator `replicas`/`max_replicas`, collector `toleration_mode`, and Vector sink tuning.

## 1.5.0

* Add opt-in `prune_snapshots_on_suspend` to `chalk_sandbox`, which deletes older completed snapshots after an in-place suspend, including completed manual snapshots. This is a stopgap until the Chalk server prunes old suspension snapshots itself, after which it will be deprecated.
* Add optional `chalk_workload_identity` to `chalk_sandbox`: run the sandbox as its own workload principal (`mode = "workload_principal"`) and declare platform-managed `oidc_token_files`, e.g. for GCP workload identity federation without a key in the sandbox. `oidc_token_files` is a set (order does not matter) and requires host compute, so it is rejected at plan time with `runtime = "kube"`. Changing it replaces the sandbox. Requires a Chalk API server that supports sandbox workload identity.

## 1.3.0

* Add `chalk_sandbox_exec` to run one-shot commands in an existing running sandbox. It requires an environment, validates Go duration timeouts at plan time, keeps write-only `stdin` out of state, retains the last 16 KiB of output, and re-runs when `triggers` change.
* Move `chalk_sandbox` to the v2 sandbox API, add opt-in in-place suspend and restore with `desired_state`, preserve unmanaged lifecycle state and server-generated names as null, and make snapshot cleanup on destroy best-effort. Update `chalk-go` to v1.3.30. This requires a Chalk API server that supports the v2 sandbox and sandbox snapshot services.
* `runtime` no longer has a provider-side default; an unset runtime uses the server default (host compute). Set `runtime = "kube"` to keep a Kubernetes pod; note `kube` + `network_policy` is rejected by the server.

## 1.2.0

* Add optional `victoria_metrics` sizing to `chalk_telemetry`: `storage_size`, `storage_replicas`, `insert_replicas`, and `auth_replicas`. Updates preserve unconfigured VictoriaMetrics settings; removing configuration leaves live sizing unchanged.
* Preserve computed telemetry state when an update only relinquishes ownership of optional settings.

## 1.1.1

* Update managed AWS and GCP VPC configurations in place using field masks, including GCP subnet secondary IP ranges. Wait for asynchronous updates to finish and preserve the applied configuration when an update fails.
* Update `chalk-go` and its generated protobuf module to `v1.3.29`. VPC updates require a Chalk API server supporting `UpdateCloudComponentVpc`.

## 1.1.0

* Add optional `machine_size` (`micro`, `small`, `medium`, or `large`) to `chalk_cluster_gateway`, including inferred Envoy resource requests and generation-constrained AWS/GCP placement. Conflicts with `nodepool`; omitted values retain default placement.
* Update `chalk-go` and its generated protobuf module to `v1.3.28`.

## 1.0.4

NOTES:

* Restore the read-only `designator` attribute on `chalk_managed_cloud_storage`, `chalk_unmanaged_cloud_storage`, `chalk_managed_container_registry`, `chalk_unmanaged_container_registry`, `chalk_managed_cluster`, `chalk_managed_aws_vpc`, and `chalk_managed_gcp_vpc`. The server generates it and it cannot be derived, and it appears in managed cluster DNS zones, so it must be readable from Terraform.

## 1.0.2

NOTES:

* Remove read-only (computed) attributes from provider resources. They could not be set and only added `(known after apply)` noise to plans. Existing state is cleaned up automatically on the next refresh; the only configs affected are ones that referenced a removed field (e.g. in an `output`), which must drop the reference. `id` and `chalk_service_token`'s `client_id`/`client_secret` are unchanged. Removed per resource:
  * `chalk_managed_cloud_storage`: `managed`, `name`, `designator`, `team_id`, `applied_at`, `created_at`, `updated_at`
  * `chalk_unmanaged_cloud_storage`: `managed`, `name`, `designator`, `team_id`, `applied_at`, `created_at`, `updated_at`
  * `chalk_managed_container_registry`: `kind`, `managed`, `designator`, `team_id`, `applied_at`, `created_at`, `updated_at`
  * `chalk_unmanaged_container_registry`: `kind`, `managed`, `designator`, `team_id`, `applied_at`, `created_at`, `updated_at`
  * all cloud storage binding resources: `created_at`, `updated_at`
  * `chalk_managed_cluster`: `name`, `kind`, `designator`
  * `chalk_managed_aws_vpc`, `chalk_managed_gcp_vpc`: `name`, `designator`
  * `chalk_project`, `chalk_kubernetes_cluster`: `team_id`
  * `chalk_scaling_group`: `status`, `status_message`

## 1.0.0

BREAKING CHANGES:

* `resource/chalk_managed_environment`, `resource/chalk_unmanaged_environment`: Remove deprecated `environment_buckets` attribute. Use the environment-scoped cloud storage binding resources instead (`chalk_environment_dataset_cloud_storage_binding`, `chalk_environment_plan_stages_cloud_storage_binding`, `chalk_environment_source_bundle_cloud_storage_binding`, `chalk_environment_model_registry_cloud_storage_binding`).
* Remove deprecated `chalk_environment` resource. Use `chalk_managed_environment` or `chalk_unmanaged_environment` instead.
* Remove deprecated `chalk_cluster_background_persistence` resource. Use `chalk_unmanaged_cluster_background_persistence` instead.

See the [v1.0.0 upgrade guide](docs/guides/v1-upgrade-guide.md) for migration steps.
