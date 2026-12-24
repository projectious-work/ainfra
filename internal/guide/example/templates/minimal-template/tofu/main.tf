resource "terraform_data" "example" {
  input = {
    environment_name = var.environment_name
  }
}
