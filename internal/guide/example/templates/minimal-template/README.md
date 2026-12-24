# minimal-template

Provider-free starting point. It creates one local `terraform_data` object,
opens no listener, needs no credentials, and has no billable cost.

The native API is in [`docs/variables.md`](docs/variables.md). Each deployment
must select a state path in its `backend.hcl` that outlives a single run.

```sh
tofu -chdir=tofu fmt -check
tofu -chdir=tofu init -backend-config="path=/absolute/private/path/state.tfstate"
tofu -chdir=tofu validate
tofu -chdir=tofu plan -var-file=../examples/minimal/terraform.tfvars -out=plan.tfplan
tofu -chdir=tofu apply plan.tfplan
tofu -chdir=tofu plan -destroy -var-file=../examples/minimal/terraform.tfvars -out=destroy.tfplan
tofu -chdir=tofu apply destroy.tfplan
```
