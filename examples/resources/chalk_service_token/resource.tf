resource "chalk_service_token" "deploy" {
  name           = "ci-deploy"
  environment_id = chalk_unmanaged_environment.example.id
  permissions = [
    "PERMISSION_DEPLOY_CREATE",
    "PERMISSION_QUERY_ONLINE",
  ]
}
