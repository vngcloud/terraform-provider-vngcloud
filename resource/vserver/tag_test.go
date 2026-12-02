package vserver

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/vngcloud/terraform-provider-vngcloud/client"
	"github.com/vngcloud/terraform-provider-vngcloud/client/vserver"
)

func TestValidateTags(t *testing.T) {
	ok := map[string]interface{}{"env": "prod", "app/name": "web.v1", "a_b-c": "x.y/z"}
	if _, errs := validateTags(ok, "tags"); len(errs) != 0 {
		t.Fatalf("expected no error, got %v", errs)
	}
	bad := []map[string]interface{}{
		{"version": "v1"},                   // value too short
		{"ab": "test"},                      // key too short
		{"team:a": "abc"},                   // ':' not allowed
		{"note": ""},                        // empty value
		{strings.Repeat("k", 256): "value"}, // key too long
	}
	for _, m := range bad {
		if _, errs := validateTags(m, "tags"); len(errs) != 1 {
			t.Fatalf("expected 1 error for %v, got %v", m, errs)
		}
	}
}

func TestExpandTagsSorted(t *testing.T) {
	got := expandTags(map[string]interface{}{"team": "backend", "env": "prod"})
	want := []vserver.TagRequest{{Key: "env", Value: "prod"}, {Key: "team", Value: "backend"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestExpandTagsEmpty(t *testing.T) {
	got := expandTags(map[string]interface{}{})
	if got == nil || len(got) != 0 {
		t.Fatalf("expected empty non-nil slice, got %#v", got)
	}
}

func TestFlattenTagsDropsSystemTags(t *testing.T) {
	got := flattenTags([]vserver.TagDto{
		{Key: "vng.zone", Value: "HCM03-1A", SystemTag: true},
		{Key: "vng.zone", Value: "my-zone", SystemTag: false},
		{Key: "env", Value: "prod", SystemTag: false},
	})
	want := map[string]string{"vng.zone": "my-zone", "env": "prod"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestFlattenTagsDuplicateKeyDeterministic(t *testing.T) {
	a := flattenTags([]vserver.TagDto{{Key: "env", Value: "prod"}, {Key: "env", Value: "dev"}})
	b := flattenTags([]vserver.TagDto{{Key: "env", Value: "dev"}, {Key: "env", Value: "prod"}})
	if !reflect.DeepEqual(a, b) || a["env"] != "dev" {
		t.Fatalf("expected env=dev in both orders, got %v and %v", a, b)
	}
}

func TestFlattenTagsEmpty(t *testing.T) {
	if got := flattenTags(nil); got == nil || len(got) != 0 {
		t.Fatalf("expected empty non-nil map, got %#v", got)
	}
}

func TestTagReadForbidden(t *testing.T) {
	if err := tagReadForbidden("secg-1", map[string]interface{}{}); err != nil {
		t.Fatalf("empty state must not fail, got %v", err)
	}
	err := tagReadForbidden("secg-1", map[string]interface{}{"env": "prod"})
	if err == nil || !strings.Contains(err.Error(), "vserver:ListTagByResourceId") {
		t.Fatalf("expected permission error, got %v", err)
	}
}

func newTestClient(baseURL string) *client.Client {
	return &client.Client{VserverClient: vserver.NewAPIClient(vserver.NewConfiguration(baseURL, http.DefaultClient))}
}

func TestReadTagsForbiddenOnCreateDoesNotFail(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	defer srv.Close()

	d := schema.TestResourceDataRaw(t, map[string]*schema.Schema{"tags": tagsSchema()},
		map[string]interface{}{"tags": map[string]interface{}{"env": "prod"}})
	d.SetId("secg-1")
	d.MarkNewResource()

	// The resource already exists in the cloud: failing here would taint it and
	// make the next apply destroy and recreate it.
	if err := readTags(newTestClient(srv.URL), d, "pro-1"); err != nil {
		t.Fatalf("403 during create must not fail, got %v", err)
	}
}

func TestValidateTagsRejectsKeysDifferingOnlyByCase(t *testing.T) {
	_, errs := validateTags(map[string]interface{}{"Env": "abc", "env": "abc"}, "tags")
	if len(errs) != 1 || !strings.Contains(errs[0].Error(), "case") {
		t.Fatalf("expected 1 case error, got %v", errs)
	}
}

func TestReconcileTagCaseKeepsConfiguredSpelling(t *testing.T) {
	// The gateway reuses an existing project tag row "env=prod" for "ENV=Prod".
	got := reconcileTagCase(
		map[string]string{"env": "prod", "team": "backend"},
		map[string]interface{}{"ENV": "Prod", "team": "backend"},
	)
	want := map[string]string{"ENV": "Prod", "team": "backend"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestReconcileTagCaseKeepsRealDrift(t *testing.T) {
	// A different value (not only case) is drift and must be reported as is.
	got := reconcileTagCase(map[string]string{"env": "dev"}, map[string]interface{}{"env": "prod"})
	want := map[string]string{"env": "dev"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestReconcileTagCaseSameKeyValueCaseOnly(t *testing.T) {
	got := reconcileTagCase(map[string]string{"env": "prod"}, map[string]interface{}{"env": "Prod"})
	want := map[string]string{"env": "Prod"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}
