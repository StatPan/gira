package gira

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCoreCommandSpecsCoverHighValueCommands(t *testing.T) {
	required := [][]string{
		{"setup", "global"},
		{"workspace", "repos", "sync"},
		{"workspace", "status"},
		{"queue", "list"},
		{"queue", "next"},
		{"queue", "handoff"},
		{"queue", "take"},
		{"dispatch", "goal"},
		{"pm", "compile"},
		{"pm", "record"},
		{"pm", "context"},
		{"jira", "init"},
		{"jira", "mirror"},
		{"jira", "transition"},
		{"ticket", "new"},
		{"ticket", "start"},
		{"ticket", "pr"},
		{"ticket", "checks"},
		{"ticket", "wait"},
		{"ticket", "finish"},
		{"ticket", "status"},
	}
	for _, path := range required {
		spec, ok := FindCommandSpec(path...)
		if !ok {
			t.Fatalf("missing command metadata for %q", strings.Join(path, " "))
		}
		if strings.TrimSpace(spec.Summary) == "" || strings.TrimSpace(spec.Usage) == "" || len(spec.Examples) == 0 || len(spec.Docs) == 0 {
			t.Fatalf("incomplete metadata for %q: %+v", strings.Join(path, " "), spec)
		}
	}
}

func TestHighValueCommandDocsSurfaces(t *testing.T) {
	for _, path := range [][]string{{"ticket", "new"}, {"setup", "global"}, {"workspace", "repos", "sync"}} {
		spec, ok := FindCommandSpec(path...)
		if !ok {
			t.Fatalf("missing command metadata for %q", strings.Join(path, " "))
		}
		if len(spec.GuideTopics) == 0 {
			t.Fatalf("%q must declare guide coverage", strings.Join(path, " "))
		}
		if !containsString(spec.Docs, "README.md") && !containsDocsSite(spec.Docs) {
			t.Fatalf("%q must be visible in README or docs-site: %+v", strings.Join(path, " "), spec.Docs)
		}
	}
}

func TestCommandReferenceDocsSiteIsGeneratedFromRegistry(t *testing.T) {
	want := RenderCommandReferenceMarkdown(CoreCommandSpecs())
	path := filepath.Join("..", "..", "docs-site", "command-reference.md")
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read command reference: %v", err)
	}
	if string(got) != want {
		t.Fatalf("%s is out of sync with command registry; regenerate it from RenderCommandReferenceMarkdown(CoreCommandSpecs())", path)
	}
}

var publicRootHelpCommands = []string{
	"guide", "status", "report", "stats", "release", "config", "init", "adopt",
	"ticket", "new", "start", "workspace", "projects", "repo", "feature",
	"milestone", "sprint", "dispatch", "goal", "queue", "pm", "mcp", "setup",
	"run", "epic", "upgrade", "cache", "completion", "version", "audit", "ops",
	"work", "dev",
}

var publicCommandAliasTargets = map[string]string{"new": "ticket new", "start": "ticket start"}

var expectedPublicCommandTiers = map[string]CommandTier{
	"guide":    CommandTierAssist,
	"init":     CommandTierManagedDelivery,
	"adopt":    CommandTierManagedDelivery,
	"projects": CommandTierManagedDelivery,
	"repo":     CommandTierManagedDelivery,
	"sprint":   CommandTierManagedDelivery,
	"work":     CommandTierCompatibility,
	"dev":      CommandTierCompatibility,
}

var expectedPublicCommandAliases = map[string]string{
	"guide":    "gira docs",
	"upgrade":  "gira update",
	"ops sync": "gira sync",
}

func TestCoreCommandSpecsCoverPublicRootHelpCommands(t *testing.T) {
	if err := publicCommandCoverageError(CoreCommandSpecs()); err != nil {
		t.Fatal(err)
	}
}

func TestPublicCommandCoverageRejectsMissingSpec(t *testing.T) {
	withoutInit := removeCommandSpec(CoreCommandSpecs(), "init")
	err := publicCommandCoverageError(withoutInit)
	if err == nil || !strings.Contains(err.Error(), `"init"`) {
		t.Fatalf("coverage gate error = %v, want missing init spec", err)
	}

	wrongTier := append([]CommandSpec(nil), CoreCommandSpecs()...)
	for i := range wrongTier {
		if len(wrongTier[i].Path) == 1 && wrongTier[i].Path[0] == "guide" {
			wrongTier[i].Tier = CommandTierSupporting
			break
		}
	}
	err = publicCommandCoverageError(wrongTier)
	if err == nil || !strings.Contains(err.Error(), `"guide"`) {
		t.Fatalf("coverage gate error = %v, want tier mismatch for guide", err)
	}
}

func publicCommandCoverageError(specs []CommandSpec) error {
	for _, name := range publicRootHelpCommands {
		if target, ok := publicCommandAliasTargets[name]; ok {
			spec, found := findCommandSpecIn(specs, strings.Split(target, " ")...)
			if !found || !containsString(spec.Adapter.Aliases, "gira "+name) {
				return fmt.Errorf("public command %q has no registry spec or compatibility alias", name)
			}
			continue
		}
		if _, found := findTopLevelCommandSpec(specs, name); !found {
			return fmt.Errorf("public root-help command %q has no registry spec", name)
		}
	}
	for name, want := range expectedPublicCommandTiers {
		spec, found := findTopLevelCommandSpec(specs, name)
		if !found {
			return fmt.Errorf("public command %q has no registry spec", name)
		}
		if spec.Tier != want {
			return fmt.Errorf("public command %q tier = %q, want %q", name, spec.Tier, want)
		}
	}
	for path, alias := range expectedPublicCommandAliases {
		spec, found := findCommandSpecIn(specs, strings.Split(path, " ")...)
		if !found || !containsString(spec.Adapter.Aliases, alias) {
			return fmt.Errorf("public command %q must record alias %q", path, alias)
		}
	}
	return nil
}

func findTopLevelCommandSpec(specs []CommandSpec, name string) (CommandSpec, bool) {
	for _, spec := range specs {
		if len(spec.Path) > 0 && spec.Path[0] == name {
			return spec, true
		}
	}
	return CommandSpec{}, false
}

func findCommandSpecIn(specs []CommandSpec, path ...string) (CommandSpec, bool) {
	key := commandSpecKey(path)
	for _, spec := range specs {
		if commandSpecKey(spec.Path) == key {
			return spec, true
		}
	}
	return CommandSpec{}, false
}

func removeCommandSpec(specs []CommandSpec, path ...string) []CommandSpec {
	key := commandSpecKey(path)
	filtered := make([]CommandSpec, 0, len(specs))
	for _, spec := range specs {
		if commandSpecKey(spec.Path) != key {
			filtered = append(filtered, spec)
		}
	}
	return filtered
}

func TestCommandCapabilitiesCoverAdapterClasses(t *testing.T) {
	report := BuildCommandCapabilityReport(CoreCommandSpecs())
	if report.SchemaVersion != CommandCapabilitySchemaVersion {
		t.Fatalf("schema version = %q, want %q", report.SchemaVersion, CommandCapabilitySchemaVersion)
	}
	classes := map[AdapterCapabilityClass]bool{}
	byCanonical := map[string]CommandCapabilityEntry{}
	for _, command := range report.Commands {
		if command.Capability == "" {
			t.Fatalf("%s missing capability class", command.Canonical)
		}
		if command.JSONSupport == "" {
			t.Fatalf("%s missing JSON support metadata", command.Canonical)
		}
		if command.Tier == "" {
			t.Fatalf("%s missing discovery tier", command.Canonical)
		}
		if len(command.Docs) == 0 {
			t.Fatalf("%s missing docs references", command.Canonical)
		}
		classes[command.Capability] = true
		byCanonical[command.Canonical] = command
	}
	for _, class := range []AdapterCapabilityClass{AdapterCapabilityRead, AdapterCapabilityDryRunMutation, AdapterCapabilityApplyMutation, AdapterCapabilityUnsupported} {
		if !classes[class] {
			t.Fatalf("capability report missing class %q", class)
		}
	}
	assertCapability := func(canonical string, want AdapterCapabilityClass) {
		t.Helper()
		got, ok := byCanonical[canonical]
		if !ok {
			t.Fatalf("missing capability entry for %s", canonical)
		}
		if got.Capability != want {
			t.Fatalf("%s capability = %q, want %q", canonical, got.Capability, want)
		}
	}
	assertCapability("gira ticket status", AdapterCapabilityRead)
	assertCapability("gira goal report", AdapterCapabilityRead)
	assertCapability("gira queue list", AdapterCapabilityRead)
	assertCapability("gira queue next", AdapterCapabilityRead)
	assertCapability("gira queue handoff", AdapterCapabilityRead)
	assertCapability("gira queue take", AdapterCapabilityApplyMutation)
	assertCapability("gira dispatch goal", AdapterCapabilityRead)
	assertCapability("gira completion", AdapterCapabilityRead)
	assertCapability("gira goal plan", AdapterCapabilityApplyMutation)
	assertCapability("gira ticket start", AdapterCapabilityApplyMutation)
	assertCapability("gira stats workspace", AdapterCapabilityUnsupported)
	if byCanonical["gira completion"].JSONSupport != JSONSupportNone {
		t.Fatalf("completion JSON support = %q, want %q", byCanonical["gira completion"].JSONSupport, JSONSupportNone)
	}
	if !containsString(byCanonical["gira goal report"].Aliases, "gira goal dossier") {
		t.Fatalf("goal report capability must expose goal dossier alias: %+v", byCanonical["gira goal report"])
	}
	if !containsString(byCanonical["gira ticket view"].Aliases, "gira ticket show") {
		t.Fatalf("ticket view capability must expose ticket show alias: %+v", byCanonical["gira ticket view"])
	}
	if byCanonical["gira ticket handoff"].Tier != CommandTierManagedDelivery || byCanonical["gira ticket handoff"].WorkflowRole != "canonical_single_issue_agent_entry_point" {
		t.Fatalf("ticket handoff must be the managed single-issue entry point: %+v", byCanonical["gira ticket handoff"])
	}
	if byCanonical["gira dispatch goal"].Tier != CommandTierAdvancedOrchestration || byCanonical["gira dispatch goal"].WorkflowRole != "canonical_goal_agent_entry_point" {
		t.Fatalf("dispatch goal must be the advanced Goal entry point: %+v", byCanonical["gira dispatch goal"])
	}
	if byCanonical["gira config storage"].Tier != CommandTierAssist || byCanonical["gira workspace status"].Tier != CommandTierManagedDelivery || byCanonical["gira ops limit"].Tier != CommandTierSupporting {
		t.Fatalf("key command tiers do not match help guidance: config=%q workspace=%q ops=%q", byCanonical["gira config storage"].Tier, byCanonical["gira workspace status"].Tier, byCanonical["gira ops limit"].Tier)
	}
	for _, alias := range []string{"gira new", "gira t new", "gira t n"} {
		if !containsString(byCanonical["gira ticket new"].Aliases, alias) {
			t.Fatalf("ticket new capability must expose %q: %+v", alias, byCanonical["gira ticket new"])
		}
	}
}

func TestCoreCommandSpecsAllHaveDiscoveryTiers(t *testing.T) {
	for _, spec := range CoreCommandSpecs() {
		if spec.Tier == "" {
			t.Fatalf("%q has no discovery tier", strings.Join(spec.Path, " "))
		}
	}
}

func TestCommandCapabilitiesDocsSiteIsGeneratedFromRegistry(t *testing.T) {
	want := RenderCommandCapabilitiesMarkdown(CoreCommandSpecs())
	path := filepath.Join("..", "..", "docs-site", "command-capabilities.md")
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read command capabilities: %v", err)
	}
	if string(got) != want {
		t.Fatalf("%s is out of sync with command registry; regenerate it from RenderCommandCapabilitiesMarkdown(CoreCommandSpecs())", path)
	}
}

func TestRenderGuideCommandSectionUsesRegistryExamples(t *testing.T) {
	out := RenderGuideCommandSection("ticket", []CommandSpec{
		{
			Path:        []string{"ticket", "new"},
			Summary:     "Create a ticket.",
			Usage:       "gira ticket new \"Title\" --dry-run",
			GuideTopics: []string{"ticket"},
			Examples:    []CommandExample{{Summary: "Preview", Command: "gira ticket new \"Title\" --dry-run"}},
		},
		{
			Path:        []string{"setup", "global"},
			Summary:     "Set up global config.",
			Usage:       "gira setup global --dry-run",
			GuideTopics: []string{"quickstart"},
			Examples:    []CommandExample{{Summary: "Preview", Command: "gira setup global --dry-run"}},
		},
	})
	if !strings.Contains(out, "Create a ticket.") || !strings.Contains(out, "Example: gira ticket new") {
		t.Fatalf("guide section missing ticket metadata:\n%s", out)
	}
	if strings.Contains(out, "setup global") {
		t.Fatalf("guide section included wrong topic:\n%s", out)
	}
}

func TestCommandReferenceLabelsTiersRolesAndCompatibility(t *testing.T) {
	out := RenderCommandReferenceMarkdown([]CommandSpec{{
		Path: []string{"ticket", "handoff"}, Summary: "Build a handoff.", Usage: "gira ticket handoff 1",
		Tier: CommandTierManagedDelivery, WorkflowRole: "canonical_single_issue_agent_entry_point",
		Adapter: adapterRead(JSONSupportStable, "gira ticket delegate"),
	}})
	for _, want := range []string{"Discovery tier: `managed_delivery`", "Workflow role: `canonical_single_issue_agent_entry_point`", "Compatibility aliases: `gira ticket delegate`"} {
		if !strings.Contains(out, want) {
			t.Fatalf("reference missing %q:\n%s", want, out)
		}
	}
}

func containsDocsSite(values []string) bool {
	for _, value := range values {
		if strings.HasPrefix(value, "docs-site/") {
			return true
		}
	}
	return false
}
