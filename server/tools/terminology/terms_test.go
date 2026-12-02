package main

import "testing"

func TestRepositoryTerminologyTechnicalContextAllowlistIsNarrow(t *testing.T) {
	for _, line := range []string{
		"Store state in ~/Library/Application Support/Lumilio.",
		"Clone the source repository before building.",
		"复制代码仓库中的 compose.yml。",
	} {
		if !allowedRepositoryTermContext("site/docs/en/example.md", line) {
			t.Fatalf("technical context rejected: %q", line)
		}
	}
	for _, line := range []string{
		"Open your Library",
		"The storage root is offline",
		"The Repository Root is offline",
		"打开图库",
		"资源库根不可用",
	} {
		if allowedRepositoryTermContext("site/docs/en/example.md", line) {
			t.Fatalf("product synonym unexpectedly allowed: %q", line)
		}
	}
}

func TestDeveloperMarkdownCannotBypassRepositoryTerminology(t *testing.T) {
	for _, line := range []string{"# Library", "打开图库"} {
		if !userFacingTerminologyViolation("site/docs/zh-cn/user-manual/developer/example.md", line) {
			t.Fatalf("developer Markdown bypassed product terminology: %q", line)
		}
	}
	for _, line := range []string{
		"Store state in ~/Library/Application Support/Lumilio.",
		"Clone the source repository before building.",
	} {
		if !allowedRepositoryTermContext("site/docs/en/user-manual/developer/example.md", line) {
			t.Fatalf("legitimate technical phrase rejected: %q", line)
		}
	}
}

func TestMarkdownCapabilityLabelGateDistinguishesFeatureProse(t *testing.T) {
	for _, line := range []string{
		"| Semantic Search | enabled |",
		"- **Face Recognition**: enabled",
		"- OCR",
		"| 物种识别 | 可用 |",
	} {
		if !retiredMarkdownCapabilityLabel("site/docs/en/example.md", line) {
			t.Fatalf("retired capability label accepted: %q", line)
		}
	}
	if !userFacingTerminologyViolation("site/docs/en/user-manual/use/semantic-search.md", "# Semantic Search") {
		t.Fatal("semantic-search feature filename bypassed a retired capability label")
	}
	if !userFacingTerminologyViolation("site/docs/en/user-manual/use/ocr-search.md", "- OCR") {
		t.Fatal("ocr-search feature filename bypassed a retired capability label")
	}
	for _, line := range []string{
		"Image Semantic Analysis enables semantic search.",
		"| OCR Text Recognition | enabled |",
		"BioCLIP Species Recognition identifies plants.",
	} {
		if retiredMarkdownCapabilityLabel("site/docs/en/example.md", line) {
			t.Fatalf("canonical label or feature prose rejected: %q", line)
		}
	}
}

func TestMusicBrowseLabelDoesNotAllowStorageSynonyms(t *testing.T) {
	line := `t("music.browse.title", "Library")`
	if !allowedRepositoryTermContext("web/src/features/music/components/MusicNavigation.tsx", line) {
		t.Fatal("Music navigation label was rejected")
	}
	if allowedRepositoryTermContext("web/src/features/settings/Storage.tsx", line) {
		t.Fatal("Music label exception escaped the listening domain")
	}
	if allowedRepositoryTermContext("web/src/features/music/components/MusicNavigation.tsx", `t("storage.title", "Library")`) {
		t.Fatal("storage synonym was accepted inside Music")
	}
}

func TestAITermsGateKeepsTheProtocolRoleLegalInCode(t *testing.T) {
	for _, tc := range []struct {
		relative, line string
		want           bool
	}{
		{"web/src/locales/zh/translation.json", `"title": "Lumen 智能",`, true},
		{"web/src/locales/zh/translation.json", `"title": "助手",`, true},
		{"site/docs/zh-cn/guide.md", "Lumilio Agent 是整理助手。", true},
		{"web/src/locales/en/translation.json", `"title": "Assistant",`, true},
		{"site/docs/en/guide.md", "Lumilio Agent is the organizing assistant.", true},
		{"web/src/features/lumilio/state/blocks.ts", `if (message.role === "assistant") {`, false},
		{"web/src/locales/en/translation.json", `"title": "Lumilio Agent",`, false},
		{"web/src/locales/zh/translation.json", `"nav": "Lumen Intelligence",`, false},
	} {
		if got := userFacingTerminologyViolation(tc.relative, tc.line); got != tc.want {
			t.Errorf("%s: %q: got %v, want %v", tc.relative, tc.line, got, tc.want)
		}
	}
}
