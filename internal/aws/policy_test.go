package aws

import (
	"encoding/json"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
)

// policyMarker comes right before the README's policy block.
const policyMarker = "<!-- minimal-iam-policy: checked by internal/aws/policy_test.go -->"

// readmePolicy returns the actions the README's minimal IAM policy allows.
func readmePolicy(t *testing.T) []string {
	t.Helper()
	b, err := os.ReadFile("../../README.md")
	if err != nil {
		t.Fatal(err)
	}
	_, after, ok := strings.Cut(string(b), policyMarker)
	if !ok {
		t.Fatalf("README has no %q", policyMarker)
	}
	_, after, ok = strings.Cut(after, "```json\n")
	if !ok {
		t.Fatal("no ```json block after the policy marker")
	}
	block, _, ok := strings.Cut(after, "```")
	if !ok {
		t.Fatal("the policy block isn't closed")
	}
	var policy struct {
		Statement []struct {
			Effect   string
			Action   []string
			Resource string
		}
	}
	if err := json.Unmarshal([]byte(block), &policy); err != nil {
		t.Fatalf("the README's policy is not JSON: %v", err)
	}
	var actions []string
	for _, s := range policy.Statement {
		if s.Effect != "Allow" {
			t.Errorf("statement effect %q, want only Allow", s.Effect)
		}
		if slices.Contains(s.Action, "kms:Decrypt") && s.Resource == "*" {
			t.Error("kms:Decrypt on every key: the policy must name the one key that encrypts Performance Insights data")
		}
		actions = append(actions, s.Action...)
	}
	slices.Sort(actions)
	return actions
}

// TestReadmePolicyIsTheAllowListPlusExtras holds ADR 0009: the documented
// policy is exactly what cwdi sends plus what AWS checks on its behalf,
// so neither can drift from the code.
func TestReadmePolicyIsTheAllowListPlusExtras(t *testing.T) {
	want := slices.Clone(extraPermissions)
	for svc, ops := range allowed {
		for op := range maps.Keys(ops) {
			want = append(want, strings.ToLower(svc)+":"+op)
		}
	}
	slices.Sort(want)
	if got := readmePolicy(t); !slices.Equal(got, want) {
		t.Errorf("README policy allows\n  %v\nwant exactly the allow-list plus extras\n  %v", got, want)
	}
}
