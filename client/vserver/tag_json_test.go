package vserver

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestUpdateTagRequestEmptyListJSON(t *testing.T) {
	req := UpdateTagRequest{
		ResourceId:     "secg-1",
		ResourceType:   "SEC-GROUP",
		TagRequestList: []TagRequest{},
	}
	b, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	got := string(b)
	want := `{"resourceId":"secg-1","resourceType":"SEC-GROUP","tagRequestList":[]}`
	if got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
}

func TestCreateRequestOmitsEmptyTags(t *testing.T) {
	b, _ := json.Marshal(CreateSecurityGroupRequest{Name: "sg", Tags: []TagRequest{}})
	if strings.Contains(string(b), "tags") {
		t.Fatalf("empty tags must be omitted, got %s", b)
	}
	b, _ = json.Marshal(CreateSecurityGroupRequest{Name: "sg", Tags: []TagRequest{{Key: "env", Value: "prod"}}})
	if !strings.Contains(string(b), `"tags":[{"key":"env","value":"prod"}]`) {
		t.Fatalf("tags missing, got %s", b)
	}
}

func TestTagDtoDecode(t *testing.T) {
	body := `[{"key":"vng.zone","value":"HCM03-1A","systemTag":true,"createdAt":"2026-10-14T00:00:00.000+00:00"},
	          {"key":"env","value":"prod","systemTag":false,"createdAt":1760400000000}]`
	var tags []TagDto
	if err := json.Unmarshal([]byte(body), &tags); err != nil {
		t.Fatal(err)
	}
	if len(tags) != 2 || !tags[0].SystemTag || tags[1].Key != "env" || tags[1].SystemTag {
		t.Fatalf("unexpected decode: %+v", tags)
	}
}
