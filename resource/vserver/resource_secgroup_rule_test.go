package vserver

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

func TestSecgroupRuleSchemaIsValid(t *testing.T) {
	r := ResourceSecgroupRule()
	if err := r.InternalValidate(nil, true); err != nil {
		t.Fatalf("invalid schema: %v", err)
	}
	if r.Schema["description"].ForceNew {
		t.Fatal("description must be updatable in place")
	}
}

// newSecgroupRuleData returns rule data whose description differs from state,
// so d.HasChange("description") is true as during a real apply.
func newSecgroupRuleData(t *testing.T, description string) *schema.ResourceData {
	d := schema.TestResourceDataRaw(t, ResourceSecgroupRule().Schema, map[string]interface{}{
		"project_id":        "pro-1",
		"security_group_id": "secg-1",
		"description":       description,
	})
	d.SetId("secr-1")
	return d
}

func TestSecgroupRuleUpdateDescription(t *testing.T) {
	var putPath string
	var putBody map[string]interface{}
	stored := "old"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPut {
			putPath = r.URL.Path
			json.NewDecoder(r.Body).Decode(&putBody)
			stored, _ = putBody["description"].(string)
			w.Write([]byte(`{"data":{"uuid":"secr-1"}}`))
			return
		}
		w.Write([]byte(`{"data":[{"uuid":"secr-1","description":"` + stored + `"}]}`))
	}))
	defer srv.Close()

	d := newSecgroupRuleData(t, "new")

	if err := resourceSecgroupRuleUpdate(d, newTestClient(srv.URL)); err != nil {
		t.Fatalf("update failed: %v", err)
	}
	if putPath != "/v2/pro-1/secgroups/secg-1/secgroupRules/secr-1" {
		t.Fatalf("unexpected PUT path %q", putPath)
	}
	if putBody["description"] != "new" {
		t.Fatalf("unexpected PUT body %v", putBody)
	}
	if got := d.Get("description"); got != "new" {
		t.Fatalf("state description = %q, want new", got)
	}
}

func TestSecgroupRuleUpdateDescriptionError(t *testing.T) {
	var failedMethod string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		failedMethod = r.Method
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte(`{"message":"illegal characters"}`))
	}))
	defer srv.Close()

	d := newSecgroupRuleData(t, "new")

	err := resourceSecgroupRuleUpdate(d, newTestClient(srv.URL))
	if err == nil || !strings.Contains(err.Error(), "illegal characters") {
		t.Fatalf("expected gateway error, got %v", err)
	}
	if failedMethod != http.MethodPut {
		t.Fatalf("error must come from the PUT, got %s", failedMethod)
	}
}
