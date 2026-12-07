# saviynt_dynamic_attribute_resource

Use the following operations to perform full lifecycle management of your Dynamic attributes for an endpoint. They allow you to:

- **Create** new dynamic attributes for an endpoint with the settings you need  
- **Read** (Retrieve) the Dynamic Attributes' current configuration  
- **Update** its configuration
- **Delete** delete the dynamic attributes for a given endpoint

[See Saviynt documentation for more details](https://docs.saviyntcloud.com/bundle/EIC-Admin-25/page/Content/Chapter17-EIC-Analytics/Managing-Analytics-v233-Later/Adding-Dynamic-Attributes-to-ES-Based-Controls.htm)
- Simple example [can be found here](./resource.tf).

## Partial Failure Recovery

When creating multiple dynamic attributes, if an error occurs partway through (e.g., a validation error on one attribute), the provider will:

1. Detect the partial failure
2. Query the API to determine which attributes were successfully created
3. Save partial state for those attributes
4. Display a warning instead of an error

Running `terraform apply` again will create the remaining attributes. This prevents the "attributename already exists" error that would otherwise occur when retrying after a partial failure.