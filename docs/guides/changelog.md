---
subcategory: ""
page_title: "Chalk Provider: Changelog"
description: |-
  Changes to Chalk Terraform resources, data sources, attributes, and required permissions.
---

# Chalk provider changelog

For migration guidance and non-schema changes, see the [project changelog](https://github.com/chalk-ai/terraform-provider-chalk/blob/main/CHANGELOG.md).

## Unreleased

### Resources

- Added attribute `chalk_cluster_gateway.request_certificate_common_name` (`bool`).
- Added attribute `chalk_telemetry.ai_trace_export` (`object`).
- Added attribute `chalk_telemetry.ai_trace_export.disabled` (`bool`).
- Added attribute `chalk_telemetry.chalk_datadog_export` (`object`).
- Added attribute `chalk_telemetry.chalk_datadog_export.logs` (`bool`).
- Added attribute `chalk_telemetry.chalk_datadog_export.metrics` (`bool`).
- Added attribute `chalk_telemetry.chalk_datadog_export.traces` (`bool`).
- Added attribute `chalk_telemetry.clickhouse_deployment_spec.serve_over_http` (`bool`).
- Added attribute `chalk_telemetry.dns_name_override` (`string`).
- Added attribute `chalk_telemetry.gpu_telemetry` (`object`).
- Added attribute `chalk_telemetry.gpu_telemetry.enabled` (`bool`).
- Added attribute `chalk_telemetry.ingest_metrics` (`object`).
- Added attribute `chalk_telemetry.ingest_metrics.enabled` (`bool`).
- Added attribute `chalk_telemetry.vector_statsd.uds` (`object`).
- Added attribute `chalk_telemetry.vector_statsd.uds.enabled` (`bool`).
- Added attribute `chalk_telemetry.victoria_metrics.datadog_export` (`object`).
- Added attribute `chalk_telemetry.victoria_metrics.datadog_export.enabled` (`bool`).
- Added attribute `chalk_telemetry.victoria_metrics.limit` (`object`).
- Added attribute `chalk_telemetry.victoria_metrics.limit.cpu` (`string`).
- Added attribute `chalk_telemetry.victoria_metrics.limit.memory` (`string`).
- Added attribute `chalk_telemetry.victoria_metrics.retention_period` (`string`).
- Added attribute `chalk_telemetry.victoria_metrics.storage_class` (`string`).
- Added attribute `chalk_telemetry.victoria_metrics.storage_limit` (`object`).
- Added attribute `chalk_telemetry.victoria_metrics.storage_limit.cpu` (`string`).
- Added attribute `chalk_telemetry.victoria_metrics.storage_limit.memory` (`string`).

## v1.7.0

### Resources

- Changed attribute `chalk_offline_store_connection.iceberg.glue_s3` from required to not required.
- Added attribute `chalk_offline_store_connection.iceberg.hms_hdfs` (`object`).
- Added attribute `chalk_offline_store_connection.iceberg.hms_hdfs.hms_uri` (`string`).
- Added attribute `chalk_offline_store_connection.iceberg.hms_hdfs.kerberos_service_principal` (`string`).
- Added attribute `chalk_offline_store_connection.iceberg.hms_hdfs.namespace` (`string`).
- Added attribute `chalk_offline_store_connection.iceberg.hms_hdfs.warehouse_uri` (`string`).
- Added attribute `chalk_service_token.environment_id` (`string`).
- Added attribute `chalk_unmanaged_cluster_background_persistence.kafka.kerberos_principal` (`string`).
- Added attribute `chalk_unmanaged_cluster_background_persistence.kafka.kerberos_service_name` (`string`).
- Changed attribute `chalk_unmanaged_cluster_background_persistence.kafka.offline_store_bus_streaming_write_topic_id` from required to not required.
- Changed attribute `chalk_unmanaged_cluster_background_persistence.kafka.offline_store_bus_upload_topic_id` from required to not required.
- Added attribute `chalk_unmanaged_cluster_background_persistence.kerberos` (`object`).
- Added attribute `chalk_unmanaged_cluster_background_persistence.kerberos.conf_secret_name` (`string`).
- Added attribute `chalk_unmanaged_cluster_background_persistence.kerberos.kdc_conf_secret_name` (`string`).
- Added attribute `chalk_unmanaged_cluster_background_persistence.kerberos.kdc_master` (`string`).
- Added attribute `chalk_unmanaged_cluster_background_persistence.kerberos.keytab_secret_name` (`string`).
- Added attribute `chalk_unmanaged_cluster_background_persistence.kerberos.realm` (`string`).
- Added attribute `chalk_unmanaged_cluster_background_persistence.kerberos.service_principals` (`list(object)`).
- Added attribute `chalk_unmanaged_cluster_background_persistence.kerberos.service_principals.host` (`string`).
- Added attribute `chalk_unmanaged_cluster_background_persistence.kerberos.service_principals.service_principal` (`string`).

## v1.6.0

### Resources

- Added attribute `chalk_telemetry.aggregator_scaling` (`object`).
- Added attribute `chalk_telemetry.aggregator_scaling.max_replicas` (`number`).
- Added attribute `chalk_telemetry.aggregator_scaling.replicas` (`number`).
- Added attribute `chalk_telemetry.customer_aggregator` (`object`).
- Added attribute `chalk_telemetry.customer_aggregator.max_replicas` (`number`).
- Added attribute `chalk_telemetry.customer_aggregator.replicas` (`number`).
- Added attribute `chalk_telemetry.customer_aggregator.request` (`object`).
- Added attribute `chalk_telemetry.customer_aggregator.request.cpu` (`string`).
- Added attribute `chalk_telemetry.customer_aggregator.request.ephemeral_storage` (`string`).
- Added attribute `chalk_telemetry.customer_aggregator.request.memory` (`string`).
- Added attribute `chalk_telemetry.vector_statsd` (`object`).
- Added attribute `chalk_telemetry.vector_statsd.listen_on_standard_udp_port` (`bool`).

## v1.5.0

### Resources

- Added attribute `chalk_sandbox.prune_snapshots_on_suspend` (`bool`).

## v1.4.0

### Resources

- Added attribute `chalk_sandbox.chalk_workload_identity` (`object`).
- Added attribute `chalk_sandbox.chalk_workload_identity.mode` (`string`).
- Added attribute `chalk_sandbox.chalk_workload_identity.oidc_token_files` (`set(object)`).
- Added attribute `chalk_sandbox.chalk_workload_identity.oidc_token_files.audience` (`string`).
- Added attribute `chalk_sandbox.chalk_workload_identity.oidc_token_files.env_var` (`string`).

## v1.3.0

### Resources

- Added `chalk_sandbox_exec`.

## v1.2.1

### Resources

- Added attribute `chalk_sandbox.desired_state` (`string`).

## v1.2.0

### Resources

- Added attribute `chalk_telemetry.victoria_metrics` (`object`).
- Added attribute `chalk_telemetry.victoria_metrics.auth_replicas` (`number`).
- Added attribute `chalk_telemetry.victoria_metrics.insert_replicas` (`number`).
- Added attribute `chalk_telemetry.victoria_metrics.storage_replicas` (`number`).
- Added attribute `chalk_telemetry.victoria_metrics.storage_size` (`string`).

## v1.1.1

No schema or permission changes.

## v1.1.0

### Resources

- Added attribute `chalk_cluster_gateway.machine_size` (`string`).

### Required permissions

- `chalk_cluster_gateway` permissions changed from `team.admin`, `deploy.read` to `team.admin` *(team-scoped)*, `deploy.read`.
- `chalk_kubernetes_cluster` permissions changed from `project.create` *(team-scoped)* to `project.create` *(team-scoped)*, `deploy.read` *(team-scoped)*.
- `chalk_managed_cluster` permissions changed from `project.create` *(team-scoped)* to `project.create` *(team-scoped)*, `deploy.read` *(team-scoped)*.

## v1.0.12

### Resources

- Added attribute `chalk_cluster_gateway.traffic_zonal_affinity` (`string`).

## v1.0.11

### Resources

- Removed attribute `chalk_cluster_host_pool.machine_family` (`string`).
- Removed attribute `chalk_environment_host_pool.machine_family` (`string`).
- Added `chalk_services_gateway_binding`.

## v1.0.9

No schema or permission changes.

## v1.0.8

### Resources

- Added `chalk_cluster_host_pool`.
- Added `chalk_environment_host_pool`.
- Removed attribute `chalk_kubernetes_cluster.data_plane_controller.host_pools` (`list(object)`).
- Removed attribute `chalk_kubernetes_cluster.data_plane_controller.host_pools.count` (`number`).
- Removed attribute `chalk_kubernetes_cluster.data_plane_controller.host_pools.cpu` (`string`).
- Removed attribute `chalk_kubernetes_cluster.data_plane_controller.host_pools.machine_family` (`string`).
- Removed attribute `chalk_kubernetes_cluster.data_plane_controller.host_pools.memory` (`string`).
- Removed attribute `chalk_kubernetes_cluster.data_plane_controller.host_pools.name` (`string`).
- Removed attribute `chalk_managed_cluster.data_plane_controller.host_pools` (`list(object)`).
- Removed attribute `chalk_managed_cluster.data_plane_controller.host_pools.count` (`number`).
- Removed attribute `chalk_managed_cluster.data_plane_controller.host_pools.cpu` (`string`).
- Removed attribute `chalk_managed_cluster.data_plane_controller.host_pools.machine_family` (`string`).
- Removed attribute `chalk_managed_cluster.data_plane_controller.host_pools.memory` (`string`).
- Removed attribute `chalk_managed_cluster.data_plane_controller.host_pools.name` (`string`).
- Added attribute `chalk_scaling_group.scaling_spec.shutdown_delay` (`string`).
- Removed attribute `chalk_scaling_group.scaling_spec.shutdown_delay_seconds` (`number`).

## v1.0.7

### Resources

- Added attribute `chalk_telemetry.runtime` (`string`).

## v1.0.6

### Resources

- Added attribute `chalk_cluster_gateway.certificate_issuer_ref` (`object`).
- Added attribute `chalk_cluster_gateway.certificate_issuer_ref.group` (`string`).
- Added attribute `chalk_cluster_gateway.certificate_issuer_ref.kind` (`string`).
- Added attribute `chalk_cluster_gateway.certificate_issuer_ref.name` (`string`).
- Added attribute `chalk_unmanaged_environment.dataplane_db_secret` (`string`).

## v1.0.5

### Resources

- Added `chalk_sandbox`.

## v1.0.4

### Resources

- Added attribute `chalk_managed_aws_vpc.designator` (`string`).
- Added attribute `chalk_managed_cloud_storage.designator` (`string`).
- Added attribute `chalk_managed_cluster.designator` (`string`).
- Added attribute `chalk_managed_container_registry.designator` (`string`).
- Added attribute `chalk_managed_gcp_vpc.designator` (`string`).
- Added attribute `chalk_telemetry.exporters` (`object`).
- Added attribute `chalk_telemetry.exporters.datadog` (`object`).
- Added attribute `chalk_telemetry.exporters.datadog.api_host` (`string`).
- Added attribute `chalk_telemetry.exporters.datadog.api_key_secret_reference` (`string`).
- Added attribute `chalk_telemetry.exporters.datadog.logs` (`object`).
- Added attribute `chalk_telemetry.exporters.datadog.logs.enabled` (`bool`).
- Added attribute `chalk_telemetry.exporters.datadog.metrics` (`object`).
- Added attribute `chalk_telemetry.exporters.datadog.metrics.enabled` (`bool`).
- Added attribute `chalk_telemetry.exporters.datadog.traces` (`object`).
- Added attribute `chalk_telemetry.exporters.datadog.traces.enabled` (`bool`).
- Added attribute `chalk_telemetry.exporters.otlp` (`object`).
- Added attribute `chalk_telemetry.exporters.otlp.authorization_header_secret_reference` (`string`).
- Added attribute `chalk_telemetry.exporters.otlp.enabled` (`bool`).
- Added attribute `chalk_telemetry.exporters.otlp.url` (`string`).
- Added attribute `chalk_unmanaged_cloud_storage.designator` (`string`).
- Added attribute `chalk_unmanaged_container_registry.designator` (`string`).
