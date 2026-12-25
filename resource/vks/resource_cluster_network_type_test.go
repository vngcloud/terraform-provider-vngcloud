package vks

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
)

func networkTypeConfig(networkType string) map[string]interface{} {
	cfg := map[string]interface{}{
		"name":   "cluster-demo",
		"vpc_id": "net-1",
		"cidr":   "172.16.0.0/16",
	}
	if networkType != "" {
		cfg["network_type"] = networkType
	}
	return cfg
}

// SimpleDiff is what the SDK runs for a plan; a nil state plans a create.
func planNetworkType(t *testing.T, stateType, configType string) (*terraform.ResourceAttrDiff, error) {
	t.Helper()
	var state *terraform.InstanceState
	if stateType != "" {
		d := schema.TestResourceDataRaw(t, ResourceCluster().Schema, networkTypeConfig(stateType))
		d.SetId("k8s-existing")
		state = d.State()
	}
	diff, err := ResourceCluster().SimpleDiff(context.Background(), state,
		terraform.NewResourceConfigRaw(networkTypeConfig(configType)), nil)
	if err != nil || diff == nil {
		return nil, err
	}
	return diff.Attributes["network_type"], nil
}

func TestNetworkType_ExistingClusterIsNeverReplaced(t *testing.T) {
	cases := []struct{ name, state, config string }{
		{"tigera, field omitted", "TIGERA", ""},
		{"tigera, field explicit", "TIGERA", "TIGERA"},
		{"calico, field explicit", "CALICO", "CALICO"},
		{"cilium, field omitted", "CILIUM_NATIVE_ROUTING", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			attr, err := planNetworkType(t, tc.state, tc.config)
			if err != nil {
				t.Fatalf("plan failed: %v", err)
			}
			if attr != nil {
				t.Fatalf("expected no network_type change, got %q -> %q (RequiresNew=%v)", attr.Old, attr.New, attr.RequiresNew)
			}
		})
	}
}

func TestNetworkType_CreateRefusesRetiredTypes(t *testing.T) {
	for _, networkType := range []string{"TIGERA", "CALICO"} {
		if _, err := planNetworkType(t, "", networkType); err == nil {
			t.Errorf("expected creating a %s cluster to fail at plan", networkType)
		}
	}
}

func TestNetworkType_CreateAcceptsSupportedTypes(t *testing.T) {
	for _, networkType := range []string{"", "CILIUM_OVERLAY", "CILIUM_NATIVE_ROUTING"} {
		if _, err := planNetworkType(t, "", networkType); err != nil {
			t.Errorf("network_type %q: unexpected error: %v", networkType, err)
		}
	}
}

// A value coming from another resource is unknown at plan; the API still checks it on apply.
func TestNetworkType_CreateAllowsValueUnknownAtPlan(t *testing.T) {
	const unknownValue = "74D93920-ED26-11E3-AC10-0800200C9A66" // SDK's hcl2shim.UnknownVariableValue
	if _, err := planNetworkType(t, "", unknownValue); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestNetworkType_CreateDefaultsToCiliumOverlay(t *testing.T) {
	d := schema.TestResourceDataRaw(t, ResourceCluster().Schema, networkTypeConfig(""))
	if err := applyDefaultNetworkType(d); err != nil {
		t.Fatal(err)
	}
	if got := d.Get("network_type"); got != "CILIUM_OVERLAY" {
		t.Fatalf("got %q", got)
	}

	d = schema.TestResourceDataRaw(t, ResourceCluster().Schema, networkTypeConfig("CILIUM_NATIVE_ROUTING"))
	if err := applyDefaultNetworkType(d); err != nil {
		t.Fatal(err)
	}
	if got := d.Get("network_type"); got != "CILIUM_NATIVE_ROUTING" {
		t.Fatalf("explicit value overwritten: %q", got)
	}
}
