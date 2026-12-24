---
page_title: "Release Notes"
description: |-
  What changed in each release of the VNG Cloud Terraform provider.
---

# Release Notes

## v1.3.25

### Enhancements

- `network_type` on `vngcloud_vks_cluster` now defaults to `CILIUM_OVERLAY` for new clusters
  (previously `TIGERA`). `TIGERA` is no longer available for new clusters: `terraform plan` reports
  an error if you create one with it. Use `CILIUM_OVERLAY` or `CILIUM_NATIVE_ROUTING`.
- Existing `TIGERA` clusters are unaffected and show no plan diff, whether or not `network_type` is
  set in the configuration.
- **Upgrade note:** earlier provider versions still request `TIGERA` when `network_type` is omitted,
  and the VKS API will stop accepting it for new clusters. Upgrade to this version, or set
  `network_type` explicitly. If you change an argument that forces an existing `TIGERA` cluster to be
  recreated, the new cluster must use a Cilium network type.
  See [vks_cluster](https://registry.terraform.io/providers/vngcloud/vngcloud/latest/docs/resources/vks_cluster#network_type).

## v1.3.23

### Enhancements

- Adds the `tags` argument (map of string) to `vngcloud_vserver_server`, `vngcloud_vserver_volume`,
  `vngcloud_vserver_network_interface`, `vngcloud_vserver_vip`, `vngcloud_vserver_network` and
  `vngcloud_vserver_secgroup`. Tags can be set at creation; later changes to `tags` are applied in
  place and do not force replacement of the resource. Keys and values must be 3-255 characters of
  letters, digits and `_ . - /`. Tags are case-insensitive within a project.
- **Upgrade note:** Terraform manages all user tags. If a resource already has tags added outside
  Terraform (for example, on the Portal) and its configuration has no `tags`, the next `apply`
  removes them. Review `terraform plan`, or add `lifecycle { ignore_changes = [tags] }` to keep
  them. System tags (`vng.*`) are not affected.
- Reading tags requires the IAM permission `vserver:ListTagByResourceId`; changing tags requires
  `vserver:UpdateTag`.

## v1.3.22

### Enhancements

- `vngcloud_vks_cluster` now supports an opt-in `logging_config` block to stream Kubernetes
  control-plane logs (`AUDIT`, `API_SERVER`, `CONTROLLER_MANAGER`, `SCHEDULER`) to an **OpenSearch**
  or **Kafka** sink. Clusters that don't declare the block are unaffected and show no plan diff.
  Set `enabled = false` (or remove the block) to disable; `password` is write-only and never read
  back from the API. Requires the control-plane logging feature to be enabled for your account.
  See [vks_cluster](https://registry.terraform.io/providers/vngcloud/vngcloud/latest/docs/resources/vks_cluster#logging_config).

## v1.3.21

### Enhancements

- Adds support for Secondary Subnet on `vngcloud_vserver_subnet`.
- Lets you turn a Floating IP on or off for a running server via `attach_floating` on `vngcloud_vserver_server`.
- Keeps Terraform state more closely in sync with your actual infrastructure.

## v1.3.20

### Bug Fixes

- Fix the `is_poc` flag behavior for `vDB` Resources. This flag is no longer `ForceNew` and can be edited after creation.

## v1.3.19

### Enhancements

- `vngcloud_vks_cluster` now accepts `list_subnet_ids` for both `SINGLE` and `MULTI` `az_strategy`
  (previously `MULTI`-only). `subnet_id` still works for backward compatibility — set one, not both.
  A `node_group` without its own `subnet_id` now correctly inherits the cluster's subnet either way.
- `auto_scale_config` update now distinguishes three cases based on the change relative to state:
  no `auto_scale_config` before and still none → unchanged, nothing sent; existing config removed
  from HCL → explicit disable sent; block present with changes → `min_size`/`max_size` updated.

### Bug Fixes

- Fixed spurious "force replacement" on `vngcloud_vks_cluster` configured with only
  `list_subnet_ids` (no `subnet_id`).
- Fixed cluster delete failing when node groups were still attached — they're now removed first.
- Fixed `auto_healing_config` not clearing in state when the API reports it as unset.
- `secondary_subnets` (`CILIUM_NATIVE_ROUTING`) is now backend-owned/computed, avoiding a stale-value
  force-replace.

## v1.3.18

### Enhancements

- `taint` on `vngcloud_vks_cluster_node_group` (and the inline `node_group` block inside
  `vngcloud_vks_cluster`) can now also be written as a list attribute, in addition to the
  existing repeated `taint { ... }` block syntax (Terraform supports both forms for this kind
  of field — see [Attributes as Blocks](https://developer.hashicorp.com/terraform/language/attr-as-blocks)).
  **Existing configs using `taint { ... }` blocks are unaffected and require no changes.**

  The new attribute form makes `taint = []` valid to explicitly clear all taints — something
  block syntax can never express, since omitting all `taint { ... }` blocks is indistinguishable
  from never having configured taints at all:

  ```hcl
  taint = [
    {
      key    = "key1"
      value  = "value1"
      effect = "PreferNoSchedule"
    },
    {
      key    = "key2"
      value  = "value2"
      effect = "NoExecute"
    }
  ]
  ```

  See "Clearing all taints" in
  [vks_cluster_node_group](https://registry.terraform.io/providers/vngcloud/vngcloud/latest/docs/resources/vks_cluster_node_group#clearing-all-taints)
  for details. Note: a single resource cannot mix both forms for the same `taint` argument —
  use either `taint { ... }` blocks or a `taint = [...]` list, not both.
