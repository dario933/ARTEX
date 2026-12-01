package agent

import (
	"slices"
	"strings"
	"testing"
)

func TestDetectRecommendedSkillsMatchesOnlyAvailable(t *testing.T) {
	available := []string{
		"wordpress-recon",
		"baas-platform-recon",
		"api-recon",
		"api-security",
		"web-authz-session",
		"tls-config-baseline",
		"k8s-cluster-audit",
	}
	signals := "Assess https://example.com/wp-json/wp/v2 and Supabase /rest/v1/ GraphQL /api/ endpoints with AWS S3"
	hints := DetectRecommendedSkills(signals, available)

	var got []string
	for _, h := range hints {
		got = append(got, h.Skill)
	}
	for _, want := range []string{"wordpress-recon", "baas-platform-recon", "api-recon", "api-security", "web-authz-session", "tls-config-baseline"} {
		if !slices.Contains(got, want) {
			t.Errorf("missing expected skill %q in %v", want, got)
		}
	}
	// cloud-recon is not in available, so it must NOT be recommended.
	if slices.Contains(got, "cloud-recon") {
		t.Errorf("unavailable skill cloud-recon recommended: %v", got)
	}
	// k8s-cluster-audit has no signal in input, so it must NOT be recommended.
	if slices.Contains(got, "k8s-cluster-audit") {
		t.Errorf("unmatched skill k8s-cluster-audit recommended: %v", got)
	}

	formatted := FormatRecommendedSkills(hints)
	if !strings.Contains(formatted, "Fast-path stack fingerprint") || !strings.Contains(formatted, "wordpress-recon") {
		t.Fatalf("unexpected FormatRecommendedSkills output: %q", formatted)
	}
}

func TestDetectRecommendedSkillsDeterministicAndEmptySafe(t *testing.T) {
	if got := DetectRecommendedSkills("", []string{"api-recon"}); len(got) != 0 {
		t.Fatalf("expected nil on empty signals, got %v", got)
	}
	if got := DetectRecommendedSkills("https://example.com", nil); len(got) != 0 {
		t.Fatalf("expected nil on empty available, got %v", got)
	}
	if s := FormatRecommendedSkills(nil); s != "" {
		t.Fatalf("expected empty string, got %q", s)
	}
}

func TestParseSkillNamesFromIndexRoundTrip(t *testing.T) {
	want := []string{"api-recon", "baas-platform-recon", "tls-config-baseline", "wordpress-recon"}
	block := SkillIndexBlock(want)
	got := ParseSkillNamesFromIndex(block)
	if !slices.Equal(got, want) {
		t.Fatalf("ParseSkillNamesFromIndex = %v, want %v", got, want)
	}
}
