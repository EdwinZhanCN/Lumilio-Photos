package main

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

var (
	retiredRepositoryTerms  = regexp.MustCompile(`(?i)\b(?:storage|repository) root\b|\blibrary\b|图库|媒体库|存储根目录|存储根|资源库根|仓库`)
	retiredCapabilityLabels = regexp.MustCompile(`["'` + "`" + `](Semantic Search|Face Recognition|OCR|Species Recognition|语义搜索|人脸识别|物种识别)["'` + "`" + `]`)
	// The AI surfaces are AI (the Settings umbrella), Lumi Agent, and Lumi
	// Intelligence, whose names are never translated. Its nodes are Lumi nodes;
	// Lumen names only the protocol and the SDK, and Lumilio only the product,
	// never an AI surface a person talks to or reads about.
	retiredAITermsChinese = regexp.MustCompile(`(?:Lumen|Lumi)\s*智能|助手`)
	retiredAINames        = regexp.MustCompile(`Lumen\s+Intelligence|\bLumen\s*(?:nodes?\b|节点)|Lumilio\s+Agent|Ask Lumilio\b|向\s*Lumilio\b`)
	// "assistant" stays legal in code: it is the chat-message role of the LLM
	// protocol. Only prose (Markdown) and translation catalogs are checked.
	retiredAITermsEnglish = regexp.MustCompile(`(?i)\bassistants?\b`)
)

// canonicalLifecycleTerms are the asset lifecycle labels whose exact en/zh
// copy is part of the product vocabulary.
var canonicalLifecycleTerms = []struct{ key, en, zh string }{
	{"assets.lifecycle.missing", "Missing", "缺失"},
	{"assets.trash.title", "Trash", "回收站"},
	{"assets.lifecycle.deletePermanently", "Delete permanently", "永久删除"},
	{"assets.lifecycle.removeMissing", "Remove missing items", "移除缺失项"},
}

// scannedPaths are the places a person reads product vocabulary that are
// maintained: the READMEs, the client (code and translation catalogs) and the
// API contract's descriptions. The user manual in site/ is frozen and not
// scanned.
var scannedPaths = []string{
	"README.md", "README.en.md",
	"client/app", "client/src", "client/packages", "client/locales",
	"server/internal/httpapi/openapi.json",
}

func checkUserFacingTerminology(root string) error {
	catalog, err := readCatalog(filepath.Join(root, catalogDir))
	if err != nil {
		return err
	}
	for _, term := range canonicalLifecycleTerms {
		entry := catalog[term.key]
		if entry["en"] != term.en || entry["zh"] != term.zh {
			return fmt.Errorf("canonical lifecycle term %s: got en %q zh %q, want en %q zh %q", term.key, entry["en"], entry["zh"], term.en, term.zh)
		}
	}

	violations, err := scanTextPaths(root, scannedPaths, userFacingTerminologyViolation)
	if err != nil {
		return err
	}
	if len(violations) > 0 {
		return fmt.Errorf(
			"User-facing terminology check found retired Repository/Storage Location, Lumen capability, or AI labels:\n%s\nUse Repository/资源库, Storage Location/存储位置, AI, Lumi Agent (never Lumilio Agent), Lumi Intelligence (never Lumen Intelligence, Lumi 智能 or 助手/Assistant), Lumi node/Lumi 节点, and the canonical capability labels.",
			strings.Join(violations, "\n"),
		)
	}
	return nil
}

// catalogDir holds the client's translation catalogs: nsh/i18n YAML files of
// `"key": {en: "...", zh: "..."}` entries.
const catalogDir = "client/locales"

func readCatalog(dir string) (map[string]map[string]string, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.yml"))
	if err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("no translation catalogs in %s", dir)
	}
	catalog := map[string]map[string]string{}
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			return nil, fmt.Errorf("read translation catalog %s: %w", file, err)
		}
		var entries map[string]any
		if err := yaml.Unmarshal(data, &entries); err != nil {
			return nil, fmt.Errorf("parse translation catalog %s: %w", file, err)
		}
		for key, value := range entries {
			if key == "_version" {
				continue
			}
			fields, ok := value.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("%s: %s is not an en/zh entry", file, key)
			}
			entry := map[string]string{}
			for locale, text := range fields {
				entry[locale], _ = text.(string)
			}
			catalog[key] = entry
		}
	}
	return catalog, nil
}

func userFacingTerminologyViolation(relative, line string) bool {
	if strings.Contains(relative, ".test.") || strings.HasSuffix(relative, "_test.go") {
		return false
	}
	if retiredRepositoryTerms.MatchString(line) && !allowedRepositoryTermContext(relative, line) {
		return true
	}
	if retiredAITermsChinese.MatchString(line) || retiredAINames.MatchString(line) {
		return true
	}
	if retiredAITermsEnglish.MatchString(line) && isProseOrCatalog(relative) {
		return true
	}
	if filepath.Ext(relative) != ".md" && retiredCapabilityLabels.MatchString(withoutCanonicalCapabilityLabels(line)) {
		return true
	}
	return filepath.Ext(relative) == ".md" && retiredMarkdownCapabilityLabel(relative, line)
}

// allowedRepositoryTermContext keeps platform and source-code vocabulary from
// being confused with the Repository product entity. These are deliberately
// narrow: adding another exception requires naming the technical context.
func allowedRepositoryTermContext(relative, line string) bool {
	lower := strings.ToLower(line)
	trimmed := strings.TrimSpace(line)
	if (strings.HasSuffix(relative, ".go") || strings.HasSuffix(relative, ".ts") || strings.HasSuffix(relative, ".tsx")) &&
		(strings.HasPrefix(trimmed, "//") || strings.HasPrefix(trimmed, "/*") || strings.HasPrefix(trimmed, "*")) &&
		!strings.HasPrefix(trimmed, "// @") && !strings.Contains(relative, "schema.d.ts") &&
		!strings.HasSuffix(relative, "/doc.ts") {
		return true
	}
	if strings.HasSuffix(relative, ".go") && !strings.Contains(line, `"`) && !strings.HasPrefix(trimmed, "// @") {
		return true
	}
	if strings.Contains(lower, "/flows/library/") {
		return true
	}
	for _, allowed := range []string{
		"~/library/", "/library/application support", "library/application support",
		"library.sqlite", "library-manifest", "library manifest", "library identity",
		"source repository", "code repository", "project repository", "git repository",
		"repository source", "repository checkout", "repository convention", "repository map",
		"component library", "icon library", "media library api", "photo library api",
		"代码仓库", "源码仓库", "项目仓库", "git 仓库", "仓库根目录", "跨仓库",
		"复制仓库中的", "公开仓库", "仓库声明的", "主仓库通过", "仓库约定",
		"仓库与组件地图", "仓库中的 `", "相邻仓库", "上游仓库", "仓库权威指南",
	} {
		if strings.Contains(lower, allowed) {
			return true
		}
	}
	return false
}

// isProseOrCatalog reports whether a scanned file holds only human-facing text:
// Markdown documentation or a translation catalog.
func isProseOrCatalog(relative string) bool {
	return filepath.Ext(relative) == ".md" ||
		strings.HasPrefix(relative, catalogDir+"/") && filepath.Ext(relative) == ".yml"
}

func retiredMarkdownCapabilityLabel(relative, line string) bool {
	trimmed := strings.TrimSpace(line)
	retiredText := withoutCanonicalCapabilityLabels(trimmed)
	labels := []string{
		"Semantic Search", "Face Recognition", "OCR", "Species Recognition",
		"语义搜索", "人脸识别", "物种识别",
	}
	for _, label := range labels {
		if strings.EqualFold(strings.Trim(retiredText, "#*|-：: `\t"), label) {
			return true
		}
		if strings.Contains(retiredText, "| "+label+" |") || strings.Contains(retiredText, "**"+label+"**") {
			return true
		}
	}
	return false
}

func withoutCanonicalCapabilityLabels(line string) string {
	for _, label := range []string{
		"Image Semantic Analysis", "Person Recognition", "OCR Text Recognition", "BioCLIP Species Recognition",
		"图像语义分析", "人物识别", "OCR文字识别", "BioCLIP物种识别",
	} {
		line = strings.ReplaceAll(line, label, "")
	}
	return line
}

func scanTextPaths(root string, paths []string, match func(relative, line string) bool) ([]string, error) {
	allowedExtensions := map[string]bool{
		".go": true, ".ts": true, ".tsx": true, ".json": true,
		".yaml": true, ".yml": true, ".md": true, ".html": true,
	}
	var matches []string
	for _, relativeRoot := range paths {
		pathRoot := filepath.Join(root, filepath.FromSlash(relativeRoot))
		err := filepath.WalkDir(pathRoot, func(path string, entry os.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if entry.IsDir() {
				if entry.Name() == "node_modules" || entry.Name() == ".git" {
					return filepath.SkipDir
				}
				return nil
			}
			if !allowedExtensions[strings.ToLower(filepath.Ext(path))] {
				return nil
			}
			relative, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			relative = filepath.ToSlash(relative)
			file, err := os.Open(path)
			if err != nil {
				return err
			}
			scanner := bufio.NewScanner(file)
			scanner.Buffer(make([]byte, 0, 64*1024), 4<<20)
			lineNumber := 0
			for scanner.Scan() {
				lineNumber++
				if match(relative, scanner.Text()) {
					matches = append(matches, fmt.Sprintf("%s:%d:%s", relative, lineNumber, scanner.Text()))
				}
			}
			scanErr := scanner.Err()
			closeErr := file.Close()
			if scanErr != nil {
				return scanErr
			}
			return closeErr
		})
		if err != nil {
			return nil, fmt.Errorf("scan user-facing terminology in %s: %w", relativeRoot, err)
		}
	}
	return matches, nil
}
