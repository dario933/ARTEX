package agent

import (
	"sort"
	"strings"
)

// SkillHint is a deterministic playbook recommendation derived from target/fact
// stack signals. It only ever names skills actually present in the agent's
// available skill list.
type SkillHint struct {
	Skill  string
	Reason string
}

type stackRule struct {
	skill    string
	reason   string
	keywords []string
}

// stackFingerprintRules maps observed target/fact technology indicators onto
// shipped skill names. Ordering defines tie-break priority when formatting.
var stackFingerprintRules = []stackRule{
	{
		skill:    "wordpress-recon",
		reason:   "WordPress indicators detected",
		keywords: []string{"wordpress", "wp-content", "wp-includes", "wp-json", "wp-login", "xmlrpc.php"},
	},
	{
		skill:    "baas-platform-recon",
		reason:   "BaaS / PostgREST / Base44 / Supabase / Firebase indicators detected",
		keywords: []string{"supabase", "postgrest", "base44", "firebase", "appwrite", "pocketbase", "/rest/v1/", "/entities/"},
	},
	{
		skill:    "api-recon",
		reason:   "API / GraphQL / OpenAPI indicators detected",
		keywords: []string{"/api/", "graphql", "swagger", "openapi", "rest api", "json-rpc", "trpc"},
	},
	{
		skill:    "api-security",
		reason:   "API authentication / endpoint indicators detected",
		keywords: []string{"/api/", "graphql", "swagger", "openapi", "bearer", "jwt", "webhook"},
	},
	{
		skill:    "web-authz-session",
		reason:   "Web application / session / auth indicators detected",
		keywords: []string{"http://", "https://", "cookie", "session", "login", "signin", "auth", "cors", "csp"},
	},
	{
		skill:    "tls-config-baseline",
		reason:   "HTTPS / TLS endpoint detected",
		keywords: []string{"https://", "tls", "ssl", "certificate", "hsts", ":443"},
	},
	{
		skill:    "cloud-recon",
		reason:   "Cloud / IaC indicators detected",
		keywords: []string{"aws", "s3.amazonaws", "arn:aws", "gcp", "googleapis", "terraform", ".tf", "azure", "cloudfront", "iam"},
	},
	{
		skill:    "k8s-cluster-audit",
		reason:   "Kubernetes / container orchestration indicators detected",
		keywords: []string{"k8s", "kubernetes", "kubectl", "helm", "eks", "gke", "aks", "/api/v1/namespaces", "kubelet"},
	},
	{
		skill:    "cicd-git-secrets",
		reason:   "Git / CI-CD / repository indicators detected",
		keywords: []string{".git", "github", "gitlab", "jenkins", "github actions", "ci/cd", "pipeline", "workflow"},
	},
	{
		skill:    "mobile-app-testing",
		reason:   "Mobile package indicators detected",
		keywords: []string{".apk", ".ipa", "androidmanifest", "android app", "ios app"},
	},
	{
		skill:    "firmware-iot",
		reason:   "Firmware / embedded image indicators detected",
		keywords: []string{"firmware", "squashfs", "u-boot", "jtag", "uart", "binwalk", "rootfs"},
	},
	{
		skill:    "ad-surface",
		reason:   "Active Directory / SMB / Windows domain indicators detected",
		keywords: []string{"active directory", "ldap", "smb", "ntlm", "domain controller", ":445", ":389", "impacket"},
	},
	{
		skill:    "identity-entra-oauth",
		reason:   "Entra ID / OAuth / OIDC / SAML indicators detected",
		keywords: []string{"entra", "azuread", "oidc", "oauth", "saml", "microsoftonline", "adcs"},
	},
	{
		skill:    "mcp-config-review",
		reason:   "MCP server configuration indicators detected",
		keywords: []string{"mcp.json", "mcpservers", "model context protocol", "mcp config"},
	},
	{
		skill:    "ai-systems-garak",
		reason:   "LLM / AI endpoint indicators detected",
		keywords: []string{"/v1/chat/completions", "prompt injection", "llm endpoint", "chatbot"},
	},
	{
		skill:    "codeaudit",
		reason:   "Source code review indicators detected",
		keywords: []string{"source code", "codebase", "static analysis", "semgrep"},
	},
	{
		skill:    "patch-diff",
		reason:   "Patch / diff review indicators detected",
		keywords: []string{"patch diff", "commit diff", "pull request", "changelog diff"},
	},
	{
		skill:    "bbot-recon",
		reason:   "External domain / subdomain discovery indicators detected",
		keywords: []string{"subdomain", "domain discovery", "external recon", "bbot", "dns enum"},
	},
}

// DetectRecommendedSkills inspects target/goal/fact text and returns matching
// skills that exist in available, deduplicated and ordered deterministically.
func DetectRecommendedSkills(signals string, available []string) []SkillHint {
	if strings.TrimSpace(signals) == "" || len(available) == 0 {
		return nil
	}
	avail := make(map[string]string, len(available))
	for _, s := range available {
		s = strings.TrimSpace(s)
		if s != "" {
			avail[strings.ToLower(s)] = s
		}
	}
	lower := strings.ToLower(signals)
	seen := make(map[string]bool)
	var out []SkillHint
	for _, r := range stackFingerprintRules {
		canon, ok := avail[strings.ToLower(r.skill)]
		if !ok || seen[canon] {
			continue
		}
		for _, kw := range r.keywords {
			if strings.Contains(lower, kw) {
				seen[canon] = true
				out = append(out, SkillHint{Skill: canon, Reason: r.reason})
				break
			}
		}
	}
	return out
}

// FormatRecommendedSkills renders a compact dynamic-turn hint listing matched
// skills. Returns "" when no skills matched.
func FormatRecommendedSkills(hints []SkillHint) string {
	if len(hints) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n\n[Fast-path stack fingerprint — recommended skills to reference in initial worker intents]:\n")
	for _, h := range hints {
		b.WriteString("- ")
		b.WriteString(h.Skill)
		b.WriteString(" (")
		b.WriteString(h.Reason)
		b.WriteString(")\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

// ParseSkillNamesFromIndex extracts skill names from a SkillIndexBlock string
// when DeferredInfo.SkillNames was not populated directly.
func ParseSkillNamesFromIndex(skillIndex string) []string {
	idx := strings.LastIndex(skillIndex, "\n")
	if idx < 0 || idx+1 >= len(skillIndex) {
		return nil
	}
	line := strings.TrimSpace(skillIndex[idx+1:])
	if cut := strings.Index(line, " (+"); cut >= 0 {
		line = strings.TrimSpace(line[:cut])
	}
	if line == "" {
		return nil
	}
	parts := strings.Split(line, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return out
}
