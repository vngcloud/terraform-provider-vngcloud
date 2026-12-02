package vserver

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"regexp"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/vngcloud/terraform-provider-vngcloud/client"
	"github.com/vngcloud/terraform-provider-vngcloud/client/vserver"
)

// Resource types understood by the vserver-gateway tag API. They must match the
// gateway constants exactly (upper case); other spellings break tag lookups.
const (
	tagResourceTypeServer           = "SERVER"
	tagResourceTypeVolume           = "VOLUME"
	tagResourceTypeNetworkInterface = "NETWORK-INTERFACE"
	tagResourceTypeVip              = "VIRTUAL-IP-ADDRESS"
	tagResourceTypeNetwork          = "NETWORK"
	tagResourceTypeSecgroup         = "SEC-GROUP"

	tagReadPermission   = "vserver:ListTagByResourceId"
	tagUpdatePermission = "vserver:UpdateTag"
)

// Same rule as the gateway (ValidationHelper): applies to both key and value.
var tagPattern = regexp.MustCompile(`^[a-zA-Z0-9_.\-/]{3,255}$`)

const tagPatternHint = "must be 3-255 characters of letters, digits, '_', '.', '-', '/'"

// tagsSchema is the shared "tags" argument. Not Computed on purpose: an absent
// "tags" means "no user tags", so removing it clears the tags on the resource.
func tagsSchema() *schema.Schema {
	return &schema.Schema{
		Type:         schema.TypeMap,
		Optional:     true,
		Elem:         &schema.Schema{Type: schema.TypeString},
		ValidateFunc: validateTags,
		Description:  "User tags of the resource. System tags (vng.*) set by VNG Cloud are not managed.",
	}
}

func validateTags(v interface{}, k string) (ws []string, errs []error) {
	tags, ok := v.(map[string]interface{})
	if !ok {
		return nil, nil
	}
	seen := make(map[string]string, len(tags))
	for key, raw := range tags {
		folded := strings.ToLower(key)
		if other, dup := seen[folded]; dup {
			errs = append(errs, fmt.Errorf("%s: keys %q and %q differ only by case; tag keys are case-insensitive", k, other, key))
			continue
		}
		seen[folded] = key
		if !tagPattern.MatchString(key) {
			errs = append(errs, fmt.Errorf("%s: invalid key %q: %s", k, key, tagPatternHint))
			continue
		}
		value, isString := raw.(string)
		if !isString {
			// Unknown at plan time; the gateway validates it on apply.
			continue
		}
		if !tagPattern.MatchString(value) {
			errs = append(errs, fmt.Errorf("%s: invalid value %q for key %q: %s", k, value, key, tagPatternHint))
		}
	}
	return ws, errs
}

// expandTags converts the "tags" map to the API list, sorted by key so requests
// are deterministic. It never returns nil: an empty list must be sent as [].
func expandTags(raw map[string]interface{}) []vserver.TagRequest {
	keys := make([]string, 0, len(raw))
	for k := range raw {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	result := make([]vserver.TagRequest, 0, len(keys))
	for _, k := range keys {
		result = append(result, vserver.TagRequest{Key: k, Value: raw[k].(string)})
	}
	return result
}

// flattenTags keeps user tags only (systemTag == false). If the same key appears
// more than once (possible through internal APIs), the smallest value wins so the
// result does not depend on the unordered API response.
func flattenTags(tags []vserver.TagDto) map[string]string {
	user := make([]vserver.TagDto, 0, len(tags))
	for _, t := range tags {
		if !t.SystemTag {
			user = append(user, t)
		}
	}
	sort.Slice(user, func(i, j int) bool {
		if user[i].Key != user[j].Key {
			return user[i].Key < user[j].Key
		}
		return user[i].Value < user[j].Value
	})
	result := make(map[string]string, len(user))
	for _, t := range user {
		if _, seen := result[t.Key]; !seen {
			result[t.Key] = t.Value
		}
	}
	return result
}

// tagReadForbidden decides what to do when reading tags returns 403. Users with a
// custom IAM policy that lacks the tag read action keep working as long as they
// do not manage tags; once tags are in state, drift cannot be detected, so fail.
func tagReadForbidden(resourceID string, stateTags map[string]interface{}) error {
	if len(stateTags) == 0 {
		log.Printf("[WARN] missing permission %s, skip reading tags of %s", tagReadPermission, resourceID)
		return nil
	}
	return fmt.Errorf("cannot read tags of %s: missing permission %q, add it to your IAM policy", resourceID, tagReadPermission)
}

// readTags loads the user tags of d.Id() into state. Call it only after the
// resource itself was found: the tag API returns [] for unknown resources.
func readTags(cli *client.Client, d *schema.ResourceData, projectID string) error {
	tags, httpResponse, err := cli.VserverClient.TagRestControllerV2Api.ListTagByResourceIdUsingGET(context.TODO(), projectID, d.Id())
	if httpResponse == nil {
		return fmt.Errorf("error reading tags of %s: %v", d.Id(), err)
	}
	if httpResponse.StatusCode == http.StatusForbidden {
		if d.IsNewResource() {
			// The resource was just created: failing here would taint it and the
			// next apply would destroy it. The next refresh reports the error.
			log.Printf("[WARN] missing permission %s, cannot verify tags of new resource %s", tagReadPermission, d.Id())
			return nil
		}
		return tagReadForbidden(d.Id(), d.Get("tags").(map[string]interface{}))
	}
	if CheckErrorResponse(httpResponse) {
		return fmt.Errorf("error reading tags of %s: %s", d.Id(), GetResponseBody(httpResponse))
	}
	if err != nil {
		return fmt.Errorf("error decoding tags of %s: %v", d.Id(), err)
	}
	return d.Set("tags", reconcileTagCase(flattenTags(tags), d.Get("tags").(map[string]interface{})))
}

// updateTags replaces all user tags of d.Id() with the configured "tags". On
// failure it marks d partial so Terraform keeps the previous tags in state.
func updateTags(cli *client.Client, d *schema.ResourceData, projectID string, resourceType string) error {
	req := vserver.UpdateTagRequest{
		ResourceId:     d.Id(),
		ResourceType:   resourceType,
		TagRequestList: expandTags(d.Get("tags").(map[string]interface{})),
	}
	httpResponse, err := cli.VserverClient.TagRestControllerV2Api.UpdateTagUsingPUT(context.TODO(), req, projectID, d.Id())
	if httpResponse == nil {
		d.Partial(true)
		return fmt.Errorf("error updating tags of %s: %v", d.Id(), err)
	}
	if httpResponse.StatusCode == http.StatusForbidden {
		d.Partial(true)
		return fmt.Errorf("cannot update tags of %s: missing permission %q, add it to your IAM policy", d.Id(), tagUpdatePermission)
	}
	if CheckErrorResponse(httpResponse) {
		d.Partial(true)
		return fmt.Errorf("error updating tags of %s: %s", d.Id(), GetResponseBody(httpResponse))
	}
	return nil
}

// reconcileTagCase keeps the spelling from prior (config or state) when the API
// returns the same key and value differing only by case. The gateway matches tags
// case-insensitively and reuses an existing project tag row, so "env=Prod" can be
// stored as "env=prod"; without this the plan would show a diff forever.
func reconcileTagCase(api map[string]string, prior map[string]interface{}) map[string]string {
	result := make(map[string]string, len(api))
	for k, v := range api {
		result[k] = v
	}
	for pk, raw := range prior {
		pv, ok := raw.(string)
		if !ok {
			continue
		}
		if av, exact := result[pk]; exact {
			if strings.EqualFold(av, pv) {
				result[pk] = pv
			}
			continue
		}
		for ak, av := range result {
			if strings.EqualFold(ak, pk) && strings.EqualFold(av, pv) {
				delete(result, ak)
				result[pk] = pv
				break
			}
		}
	}
	return result
}
