package vserver

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestNetworkInterfaceCreateKeepsIdWhenWaitFails(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPost {
			w.Write([]byte(`{"data":{"uuid":"nic-1","status":"CREATING"}}`))
			return
		}
		// Billing callback failed: the gateway marks the NIC as ERROR.
		w.Write([]byte(`{"data":{"uuid":"nic-1","status":"ERROR"}}`))
	}))
	defer srv.Close()

	d := ResourceNetworkInterface().TestResourceData()
	d.Set("project_id", "pro-1")
	d.Set("name", "nic")

	if err := resourceNetworkInterfaceCreate(d, newTestClient(srv.URL)); err == nil {
		t.Fatal("expected wait error")
	}
	// Without the ID Terraform forgets the NIC that exists in the cloud.
	if d.Id() != "nic-1" {
		t.Fatalf("expected id nic-1 to be kept for tainting, got %q", d.Id())
	}
}
