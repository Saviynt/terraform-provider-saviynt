## 0.4.1 (released)

BUG FIXES:

* **All Connection Resources:** Clarified attribute null-handling semantics across all connection resources. The provider follows standard Terraform conventions:
  - **Omit an attribute** — the value is preserved in Saviynt as-is; Terraform will not show a diff for it.
  - **Set an attribute** — Terraform actively manages the value and will detect and correct any drift.
  - **Set an attribute to `""`** — explicitly clears the value in Saviynt on the next apply.

* **All Connection Resources:** Fixed spurious `(known after apply)` entries for `id` and `connection_key` in `terraform plan` output whenever any attribute on a connection resource was changed. These two fields are provider-managed identifiers that never change after creation, but without a plan modifier Terraform marked them unknown on every update plan — cluttering the diff and making it harder to see what actually changed. Added `UseStateForUnknown()` plan modifiers to both fields across all 14 connection resource types. `msg` and `error_code` intentionally do not carry this modifier: both are set from the backend's live connection-test result, which runs on every save and can legitimately return a different value (e.g. `"Connection Failed"` when the target system is unreachable) — promising them stable in the plan would cause "Provider produced inconsistent result after apply" errors.

* **All Connection Resources:** Fixed `terraform apply` failing with a read error when a connection resource exists in Terraform state but has been deleted from the Saviynt UI. Previously, the provider's Read path did not handle the backend's 412 "not found" response, causing an error that blocked Terraform from recovering. The provider now treats a 412 on Read as "resource no longer exists" — it removes the resource from state so the next `terraform apply` plans a fresh create, consistent with standard Terraform drift-recovery behaviour. Applies to all 14 connection resource types.

## 0.4.0 (released)

FEATURES:

* **resource/saviynt_dataset_resource, data-source/saviynt_dataset:** Added Terraform support for Saviynt DataSet metadata CRUD (both `DB` and `ES` types), backed by the `createDataset`, `getDataset`, `updateDataset`, and `deleteDataset` endpoints. Immutable fields (`datasetname`, `dataset_type`, `attribute_config`) force resource replacement when changed; `displayname`, `description`, and `dataset_owner` update in place. `ValidateConfig` enforces the `DB` ⇔ `attribute_config` / `ES` ⇔ no-`attribute_config` mutual exclusion client-side so the backend's 400/412 is avoided. HTTP 412 "Dataset not found" (the Saviynt convention for 404) is handled in three places: Create's idempotency pre-check treats it as "safe to proceed", Read removes the resource from state, Delete swallows it for idempotent destroys. Response field `errorCode` uses a custom `FlexibleString` type that accepts both JSON numbers and strings since the backend is inconsistent across endpoints.

* **resource/saviynt_dataset_content_resource:** Added file-based content management for both DB and ES datasets via a single resource. Format detection order: (1) explicit `format` attribute, (2) file extension (`.csv`/`.tsv` → CSV, `.json`/`.jsonl` → JSON), (3) content sniff of the first non-whitespace byte in the file (`[`/`{` → JSON, otherwise CSV) — users rarely need to set `format` explicitly. CSV-only `replace` flag defaults to the backend's own default when omitted (currently append); set `true` explicitly for overwrite semantics on every upload. Drift detection uses a canonical sha256 of the LOCAL source file on both the plan-time and post-apply sides — the server is never queried for content hashing, which means plan values always match apply values regardless of `replace` mode, but server-side out-of-band changes are invisible to Terraform (users can `taint` to force re-upload). Destroy clears content by uploading a headers-only CSV (for CSV format) or `[{}]` (for JSON, since the backend rejects `[]`).

* **resource/saviynt_dataset_row_resource:** Added single-row CRUD for DB datasets via `addRemoveDatasetValues` and `updateDatasetValues`. Rows are identified by a user-declared `key_columns` subset (required because the backend does not return a server-assigned `dataset_valueskey` on add). Non-key column changes update in place via `updateDatasetValues`; key column changes trigger row replacement. Supports `for_each` for bulk per-row management. `ValidateConfig` and `ModifyPlan` use defensive `MapToStringMapIfKnown` / `ListToStringSliceIfKnown` helpers that tolerate element-level unknowns (common with `for_each` expansion), avoiding spurious "unknown value" errors during plan.

* **resource/saviynt_dataset_values_update_resource:** Added an action-style wrapper over `updateDatasetValues` for bulk column mutations. Every configuration attribute is `RequiresReplace`, so any change (or a bumped `triggers` map) re-invokes the API. Omit `filter` to mass-update every row, or set it to narrow to matching rows. This is an imperative resource — Read and Delete are no-ops; destroy does NOT revert the update.

## 0.3.12 (released)

BUG FIXES:

* **All Connection Resources:** Fixed silent attribute-removal bug where removing an optional attribute from a connector resource configuration (e.g. `ecc_or_s4hana` on `saviynt_sap_connection_resource`) produced "No changes" on `terraform plan` and the value persisted in Saviynt indefinitely. Two root causes: (1) user-config string attributes were declared `Optional + Computed`, which caused the Terraform Plugin Framework to carry the prior state value forward when the attribute was removed from config, so no diff was ever produced; (2) the update payload omitted null fields entirely, and the Saviynt backend's `/ECM/api/v5/testConnection` endpoint only writes attributes whose keys are present in the multipart body (an absent field is treated as "no change"). The provider now (a) declares user-config attributes as `Optional` only, so removing them produces a `"value" -> null` diff on the next plan, and (b) sends an explicit empty string on the update payload when an attribute transitions from a value to null, which the backend honors as "clear this attribute". Applies to all 14 connection resource types: AD, ADSI, DB, EntraID, GitHub REST, Okta, REST, Salesforce, SAP, SFTP, UNIX, Workday, Workday SOAP, and the shared base-connection schema. Sensitive attributes (passwords, secrets, write-only variants) are unchanged.

* **resource/saviynt_dynamic_attribute_resource:** Fixed "attributename already exists" error after a partial create failure. When creating a batch of dynamic attributes, if the backend created some before failing on a later one, Terraform previously discarded all state and the next `terraform apply` retried every attribute — failing on the ones already persisted. When the backend signals a partial-batch failure (per-attribute error map populated on the response), the provider now fetches the endpoint's current dynamic attributes, persists state for those that were created, and surfaces the original error as a warning so state is kept. Re-running `terraform apply` then goes through the update path and creates the remaining attributes.

* **resource/saviynt_security_system_resource, data-source/saviynt_security_system_datasource:** Added `create_task_action`, `manage_entity`, and `persistent_data` attributes so customers can manage these Security System settings from Terraform (previously only configurable in the Saviynt UI). `create_task_action` accepts `"EntitlementsOnly"` (the only value supported by the backend today) and is mapped by the server onto the `hostname` column, taking precedence over any `hostname` value. `manage_entity` and `persistent_data` accept `"true"` / `"false"`. Plan-time validators restrict input to the accepted values so typos are caught before apply rather than being silently coerced to `false` by the backend.

* **resource/saviynt_entitlement_type_resource:** Fixed perpetual plan diff when `request_option` is set to `NONE_BUT_CREATETASK`. The provider's display-name-to-API-value translation map was missing this entry (integer value 9, introduced in OM-16471), causing the backend's display name `"Request Form None But Create Task"` to round-trip back as an unmapped value instead of `"NONE_BUT_CREATETASK"`. This triggered a permanent diff on every subsequent plan.

* **resource/saviynt_endpoint_resource:** Fixed "Provider produced inconsistent result after apply" errors on `connection_config` when the JSON value in the `.tf` file contains spaces or formatting (e.g. `{"conf": [{}]}`) but the Saviynt API returns compact JSON (`{"conf":[{}]}`). The provider now preserves the state value whenever the API-returned JSON is semantically equal to the current state, so whitespace differences never cause plan diffs.

* **All Connection Resources:** Fixed spurious plan diffs on JSON attributes (e.g. `status_threshold_config`, `config_json`, `create_account_json`, and all similar fields) when the value in state and the value returned by the API are semantically identical JSON but differ only in whitespace or formatting. This was most visible after using `terraform -generate-config-out`, which produces `jsonencode()`-encoded values. The provider now normalises JSON attribute values to compact form when reading from the API. If the normalised API value is semantically equal to the current state value, the state value is preserved — so users who prefer pretty-printed or `jsonencode()`-encoded JSON in their `.tf` files will not see drift. This fix applies to all 13 connection resource types: AD, ADSI, REST, Entra ID, DB, SAP, Workday, Workday SOAP, Okta, UNIX, GitHub REST, SFTP, and Salesforce.

## 0.3.11 (released)

ENHANCEMENTS:

* **resource/saviynt_application_data_import_job_resource:** Added optional `single_threaded` (bool, default `false`) attribute on each `jobs` entry. When set to `true`, the trigger is created using the Saviynt backend `SapImportJob` class — matching the UI's "ApplicationDataImportJob (Single Threaded)" option. When `false` or unset, the existing `ApplicationDataImportJob` class is used, so existing configurations are unaffected.

  ```hcl
  resource "saviynt_application_data_import_job_resource" "single_threaded" {
    jobs = [
      {
        trigger_name        = "sap_single_threaded_import"
        job_group           = "DATA"
        cron_expression     = "0 0 2 * * ?"
        security_system     = "SAP_SYS1"
        accounts_or_access  = "accounts"
        external_conn       = "1"
        full_or_incremental = "full"
        single_threaded     = true
      }
    ]
  }
  ```



* **resource/saviynt_application_data_import_job_resource:** Added optional `import_tables` attribute on each `jobs` entry. The value is sent to the Saviynt REST API as `importTables` in the trigger's `valueMap`, mirroring the UI's **Import Tables** field. Primarily used for SAP connectors, where the trigger needs to limit the import to a specific table (e.g. `"USR02"`). Previously, users had to set this value manually in the Saviynt UI after Terraform created the trigger.

  ```hcl
  resource "saviynt_application_data_import_job_resource" "sap" {
    jobs = [
      {
        trigger_name        = "sap_user_master_import"
        job_group           = "DATA"
        cron_expression     = "0 33 14 * * ?"
        security_system     = "SAP_SYS1"
        accounts_or_access  = "accounts"
        external_conn       = "1"
        full_or_incremental = "full"
        import_tables       = "USR02"
      }
    ]
  }
  ```


BUG FIXES:

* **resource/saviynt_endpoint_resource:** Fixed `terraform apply` failing with `Provider returned invalid result object after apply` when creating an endpoint without setting `status_for_unique_account` in HCL. Added StatusForUniqueAccount to the Optional+Computed normalization list.

## 0.3.10 (released)

BUG FIXES:

* **resource/saviynt_entitlement_resource:** Fixed false "Map Drift Detected" errors blocking entitlement updates when `entitlement_map` or `entitlement_owners` were modified outside of Terraform.
  - Previously, the Read function compared remote state against Terraform state and raised an error if they differed, preventing `terraform apply` from overriding external changes.
  - Terraform is declarative — the Read function now always syncs the remote state into Terraform state so the Plan phase can compute the correct diff and apply the override, consistent with all other resources in this provider.

* **resource/saviynt_entitlement_resource:** Fixed `terraform import` failing when `entitlement_value` contains a colon character (e.g. AWS ARNs such as `arn:aws:iam::123456789012:role/MyRole`, Azure resource IDs, or any namespaced identifier using `:` as a separator). The import ID parser now correctly preserves the full `entitlement_value` including any colons. All other operations (create, read, update, plan) are unaffected.

* **resource/saviynt_dynamic_attribute_resource, datasource/saviynt_dynamic_attribute_datasource:** Added support for the `regex` field on dynamic attributes. The field was previously unavailable in the Terraform provider pending backend Read API support. It is now fully supported across create, update, read, import, and the datasource. Regex validation is only applicable for `NUMBER`, `STRING`, `PASSWORD`, and `LARGE TEXT` attribute types — setting it on any other type produces a plan-time error with a clear message.

NOTES:

* **State migration:** Existing `saviynt_dynamic_attribute_resource` state is automatically migrated from schema version 1 to version 2 on the next `terraform plan`. No manual action is required. The `regex` field will appear as `null` for attributes that did not previously have it configured.

## 0.3.9 (released)

ENHANCEMENTS:

* **resource/saviynt_endpoint_resource:** Added `status_for_unique_account` field to configure which account statuses are considered for unique account checking in account name rules. This field determines which account statuses are included when checking for unique accounts during account creation or management.

  **Valid Values:**
  - **Numeric Codes:** `1` (Active), `2` (Inactive), `3` (Decommission Active), `4` (Decommission Inactive)
  - **Text Values:** `All` (selects all statuses), `Manually Suspended`, `Manually Provisioned`, `SUSPENDED FROM IMPORT SERVICE`
  - **Combinations:** Supports comma-separated combinations (e.g., `"1,2,Manually Provisioned"`, `"All,3,4"`, `"1,2,3,4,Manually Suspended"`)

  **Examples:**
  ```hcl
  # Check all account statuses
  status_for_unique_account = "All"
  
  # Check active and inactive accounts only
  status_for_unique_account = "1,2"
  
  # Check active, inactive, and manually provisioned accounts
  status_for_unique_account = "1,2,Manually Provisioned"
  
  # Check all decommission statuses and manual statuses
  status_for_unique_account = "3,4,Manually Suspended,Manually Provisioned"
  ```

  **Key Features:**
  - Values are case-sensitive and order-preserving
  - Supports in-place updates without resource recreation
  - Empty string (`""`) clears all status checking
  - Multi-word values must be specified exactly (e.g., `"SUSPENDED FROM IMPORT SERVICE"`)

## 0.3.8 (released)

ENHANCEMENTS:

* **resource/saviynt_dynamic_attribute_resource:** The provider now fetches all dynamic attributes for an endpoint regardless of how many exist. Previously, endpoints with more than 100 attributes would silently have attributes dropped from state after create or refresh.

* **resource/saviynt_endpoint_resource, datasource/saviynt_endpoints_datasource, resource/saviynt_roles_enterprise_resource, datasource/saviynt_roles_datasource, resource/saviynt_entitlement_resource, datasource/saviynt_entitlement_datasource:** The provider now consistently uses backend field names (e.g. `customproperty1`) regardless of how the `readlabels` setting is configured on your EIC instance. This eliminates plan drift and inconsistencies for customers who have `readlabels=true` set globally. Requires EIC 25.Chicago.GA.Patch39 or later; on older versions the server-side `readlabels` setting still applies.

BUG FIXES:

* **provider:** Fixed token refresh for `access_token` + `refresh_token` authentication introduced in v0.3.7. When an access token expired during a long-running apply, the refresh could fail in certain environments, causing subsequent API calls to error.

* **resource/saviynt_dynamic_attribute_resource:** Fixed `terraform import` followed by `terraform apply` failing for attributes with types `CHECK BOX`, `MULTIPLE SELECT FROM LIST`, `MULTIPLE SELECT FROM SQL QUERY`, or `SINGLE SELECT FROM SQL QUERY`. After importing, the next apply would fail with an `attributetype is not valid` error.

* **resource/saviynt_dynamic_attribute_resource:** Renamed the `attribute_lable` attribute to `attribute_label` (typo fix). Update your `.tf` files to use `attribute_label`. Your existing Terraform state is migrated automatically on the next `terraform plan`.

NOTES:

* **`attribute_lable` → `attribute_label`:** Rename `attribute_lable` to `attribute_label` in your `.tf` files after upgrading. Your existing Terraform state is then migrated automatically on the next `terraform plan`.

## 0.3.7 (released)

FEATURES:

* **Provider:** Added two new authentication methods alongside the existing username/password. Auth is now priority-based:
  - **Priority 1 — OAuth2 Token Exchange:** Supply `subject_token` + `scope` to exchange an Entra ID (or other IdP) access token for a Saviynt Bearer token via `/ECM/oauth2/token`. New fields: `subject_token`, `scope`, `subject_token_type`, `grant_type`.
  - **Priority 2 — Direct Bearer Token:** Supply `access_token` to use an existing Saviynt Bearer token as-is. Optionally pair with `refresh_token` to enable auto-refresh on expiry. New fields: `access_token`, `refresh_token`.
  - **Priority 3 — Username + Password:** Existing behaviour, now the fallback. `username` and `password` are no longer required when using Priority 1 or 2.

## 0.3.6 (released)

BUG FIXES:

* **All Connection Resources:** Fixed "Provider produced inconsistent result after apply" error for `defaultsavroles` when multiple comma-separated SAV roles are specified.

* **resource/saviynt_endpoint_resource:** Fixed "Provider produced inconsistent result after apply" for `custom_property1`–`custom_property30` and their labels when the Saviynt API returns lowercase JSON keys.

* **resource/saviynt_endpoint_resource:** Setting `custom_property1`–`custom_property45` or any label field to a whitespace-only value (e.g. `" "`) now returns a validation error at plan time. Use `""` to set a field to empty.

## 0.3.5 (released)

ENHANCEMENTS:

* **datasource/saviynt_entitlement_datasource:** Added `max` and `offset` pagination parameters
  - `max` (optional, Int32): Maximum number of entitlements to return. When omitted, the backend defaults to 50.
  - `offset` (optional, Int32): Number of entitlements to skip, enabling page-by-page retrieval.
  - Without these parameters, entitlement types with more than 50 entitlements would silently return a truncated list.

BUG FIXES:

* **All Connection Resources:** `default_sav_roles` can now be set properly as a comma-separated value (e.g., `"ROLE_ADMIN,ROLE_USER"`)

* **resource/saviynt_entitlement_type_resource:** Fixed provider crash when importing an entitlement type with `request_option` set to "None(Create Task)"

## 0.3.4 (released)

BUG FIXES:

* **resource/saviynt_entitlement_resource:** Fixed entitlement type field storing display name instead of internal name during import
  - Resolved issue where importing an entitlement would populate `entitlement_type` with the display name, causing subsequent updates to fail with "Entitlement Type Not Found"

## 0.3.3 (released)

BUG FIXES:

* **All Connection Resources:** Fixed schema validation error during connection read operations
  - Resolved "data failed to match schemas in oneOf(GetConnectionDetailsResponse)" error affecting all connection types

## 0.3.2 (released)

DOCUMENTATION:

* **README:** Updated "Supported Saviynt Versions by Provider" table to reflect current version support
  - Added version 0.3.2 as the latest supported version across all EIC releases (24.10, 25.A, 25.B, 25.C)

## 0.3.1 (released)

BUG FIXES:

* **resource/saviynt_entitlement_resource:** Fixed entitlement map update functionality
  - Fixed issue where existing entitlement maps could not be updated
  - Previously only supported add/remove operations, now correctly handles field-level updates

ENHANCEMENTS:

* **resource/saviynt_entitlement_resource:** Added support for additional entitlement map fields
  - Added support for boolean fields: `request_filter`, `exclude_entitlement`, `add_dependent_task`, `remove_dependent_ent_task`

* **resource/saviynt_sftp_connection_resource:** Updated connection type configuration
  - Changed connection type from `SFTP` to `SFTPFileTransfer` to align with official Saviynt EIC documentation
  - **Note:** Ensure your EIC instance has the `SFTPFileTransfer` connection type configured for this resource to work properly
  - For setup instructions, see: [Saviynt Documentation](https://docs.saviyntcloud.com/bundle/SFTP-Certified-25/page/Content/Configuring-the-Integration-for-File-Transfer.htm#creating_a_connection_type)

## 0.3.0 (released)

FEATURES:

* **New Resource:** `saviynt_export_transport_package_resource` - Added support for exporting transport packages from Saviynt
  - Export configurations, roles, and other Saviynt objects to transport packages
  - Version-controlled exports with `export_package_version` trigger attribute
  - Support for online/offline export modes and selective object export
  
* **New Resource:** `saviynt_import_transport_package_resource` - Added support for importing transport packages into Saviynt
  - Import configurations and objects from transport package files
  - Version-controlled imports with `import_package_version` trigger attribute
  - Comprehensive import validation and error handling

* **New Resource:** `saviynt_file_upload_resource` - Added support for uploading files to Saviynt
  - Upload CSV/SAV files to Datafiles/SAV directory
  - Version-controlled uploads with `file_version` trigger attribute for re-upload scenarios
  - Support for various file types and upload locations

* **New Resource:** `saviynt_sftp_connection_resource` - Added support for managing SFTP connectors
  - Full CRUI lifecycle management (Create, Read, Update, Import)
  - Write-only attribute support for sensitive credentials (`auth_credential_value_wo`, `passphrase_wo`)
  - Support for key-based and password-based authentication methods
  - **Note**: Requires manual configuration of "Select Connector version" field in Saviynt UI after creation (see [Troubleshooting Guide](README.md#9-sftp-connection-post-creation-configuration))
  
* **New Data Source:** `saviynt_sftp_connection_datasource` - Added support for reading SFTP connector configurations
  - Authentication control with `authenticate` flag for sensitive data visibility
  - Comprehensive attribute validation and state management

* **New Resource:** `saviynt_file_transfer_job_resource` - Added support for managing file transfer jobs
  - Configure automated file transfer operations between systems
  - Support for upload and download operations with validation
  - Integration with SFTP and other file transfer protocols

* **New Resource:** `saviynt_job_control_resource` - Added support for executing Saviynt jobs
  - Execute jobs on-demand through Terraform operations
  - Version-controlled job execution with `run_job_version` trigger attribute
  - Support for multiple job types and job groups
  - Real-time job execution status and response messages

ENHANCEMENTS:

* **Connection Description Support** - Added support for setting connection descriptions through Terraform
  - All connection resources now support the `description` attribute for documentation and management purposes
  - Previously, connection descriptions could only be set through the Saviynt UI
  - Enables better infrastructure-as-code practices with comprehensive resource documentation

## 0.2.13 (Released)

FEATURES:

* **New Resource:** `saviynt_workday_soap_connection_resource` - Added support for managing Workday SOAP connectors with comprehensive configuration options
  - Full CRUI lifecycle management (Create, Read, Update, Import)
  - Write-only attribute support for sensitive data (`password_wo`, `change_pass_json_wo`, `connection_json_wo`)
* **New Data Source:** `saviynt_workday_soap_connection_datasource` - Added support for reading Workday SOAP connector configurations

ENHANCEMENTS:

* **Enhanced Connection Handling for Compulsory Attributes** - Improved support for connections with mandatory attributes (AD, DB, etc.)
  - Removed required validation for `password` and `password_wo` attributes to enable smoother Terraform operations
  - Enhanced import functionality - existing connections can now be imported without requiring credential updates

* **Version Compatibility with EIC Releases** - Added automatic validation for attribute compatibility with Saviynt EIC versions
  - Validates that resource attributes are supported in your Saviynt EIC version (25.B, 25.A, 24.10)
  - Provides clear error messages when using unsupported attributes for your EIC version
  - Supports REST, DB, Workday, GitHub REST, Security System, Entitlement Type, and Enterprise Role resources
  - Prevents deployment failures by catching version incompatibilities during planning phase

* **New 25.Chicago.EA Attributes Support** - Added support for new attributes available in Saviynt EIC 25.Chicago.EA
  - **REST Connector**: Added `app_type` attribute for CUA configuration
  - **SAP Connector**: Added `role_default_date` attribute for default end date configuration
  - **Unix Connector**: Added `server_type` attribute for server type specification
  - All new attributes include proper version validation and are available in both resource and datasource implementations
  
## 0.2.12 (Released)

FEATURES:

* **New Resource:** Added support for the following jobs:
  - Application Data Import Job: `saviynt_application_data_import_job_resource`
  - WS Retry Job: `saviynt_ws_retry_job_resource`
  - WS Retry Blocking Job: `saviynt_ws_retry_blocking_job_resource`
  - User Import Job: `saviynt_user_import_job_resource`
  - ECM Job: `saviynt_ecm_job_resource`
  - ECM SAP User Job: `saviynt_ecm_sap_user_job_resource`
  - Accounts Import Full Job: `saviynt_accounts_import_full_job_resource`
  - Accounts Import Incremental Job: `saviynt_accounts_import_incremental_job_resource`
  - Schema Role Job: `saviynt_schema_role_job_resource`
  - Schema Account Job: `saviynt_schema_account_job_resource`
  - Schema User Job: `saviynt_schema_user_job_resource`

## 0.2.11 (Released)

FEATURES:

* **New Resource:** `saviynt_entitlement_resource` - Added support for managing entitlements with comprehensive Create, Update and Read operations
* **New Data Source:** `saviynt_entitlement_datasource` - Added support for reading entitlement configurations and metadata
* **New Resource:** `saviynt_privilege_resource` - Added support for managing privileges with full lifecycle management
* **New Data Source:** `saviynt_privilege_datasource` - Added support for reading privilege configurations
* **New Resource:** `saviynt_enterprise_roles_resource` - Added support for managing enterprise roles with user assignments and hierarchical structures
* **New Data Source:** `saviynt_roles_datasource` - Added support for reading role configurations across all role types

ENHANCEMENTS:

* **Write-Only Attributes:** Added write-only variants for all sensitive connection attributes with `_wo` suffix for enhanced security
  - Sensitive data is never stored in Terraform state when using write-only attributes
  - Supported across all connector types (AD, REST, DB, EntraID, SAP, Salesforce, Workday, Unix, GitHub REST, Okta, ADSI)
* **Version Control for Write-Only Updates:** Added `wo_version` attribute to connection resources to enable updates of write-only attributes
* **Enhanced Ephemeral Resources:** Updated ephemeral resources to support all write-only attributes for improved credential management
  - File-based ephemeral resource supports loading write-only credentials from JSON files
  - Environment-based ephemeral resource supports loading write-only credentials from environment variables

SECURITY:

* Improved credential security with write-only attributes that prevent sensitive data persistence in state files
* Enhanced support for external credential management through ephemeral resources

## 0.2.10 (Released)

FEATURES:

* **New Resource:** `saviynt_okta_connection_resource` - Added support for managing Okta connectors
* **New Data Source:** `saviynt_okta_connection_datasource` - Added support for reading Okta connector configurations
* **New Resource:** `saviynt_entitlement_type_resource` - Added support for managing entitlement types
* **New Data Source:** `saviynt_entitlement_type_datasource` - Added support for reading entitlement type configurations

ENHANCEMENTS:

* Updated documentation with Okta connector examples and usage guidelines
* Added comprehensive example configurations for Okta connector resource
* Updated documentation with entitlement type examples and usage guidelines
* Added comprehensive example configurations for entitlement type resource
