# The API server and the environment run in the same Kubernetes cluster, so it uses in-cluster URLs.
resource "chalk_unmanaged_environment_urls" "example" {
  environment_id = chalk_unmanaged_environment.example.id
  service_url    = "http://service-engine-${chalk_unmanaged_environment.example.id}.${chalk_unmanaged_environment.example.kube_job_namespace}.svc.cluster.local:8080"
  branch_url     = "http://ss-branch-${chalk_unmanaged_environment.example.id}.${chalk_unmanaged_environment.example.kube_job_namespace}.svc.cluster.local:8080"
}
