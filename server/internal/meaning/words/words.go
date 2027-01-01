// Package words is the vocabulary that names the regions of the map of meaning:
// a curated list of everyday concepts in two tiers, each with its English and
// Chinese names and the phrases it is looked for by. It is written for this
// product (vocabulary.txt says what belongs in it) and copied from no list.
package words

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"fmt"
	"strings"
	"sync"
)

//go:embed vocabulary.txt
var text string

// Concept is one entry.
type Concept struct {
	// Slug is its identity: the English name in lower case, with hyphens.
	Slug string
	// Family is the slug of the broad concept it belongs to, its own for a broad
	// one.
	Family string
	En, Zh string
	// Prompts are the sentences its vector is the mean of: three to seven,
	// in lower case, in the form the model was trained on.
	Prompts []string
}

// Broad reports a concept of the upper tier, which may name a top-level region.
func (c Concept) Broad() bool { return c.Slug == c.Family }

// Digest identifies the concept's prompts, and so its vector in a given space.
func (c Concept) Digest() string { return digest(c.Prompts) }

func digest(parts []string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\n")))
	return hex.EncodeToString(sum[:8])
}

type vocabulary struct {
	all    []Concept
	at     map[string]int
	digest string
}

// load parses the embedded list, which a test of this package holds well formed:
// one that is not would name nothing.
var load = sync.OnceValue(func() vocabulary {
	all, _ := parse(text)
	v := vocabulary{all: all, at: make(map[string]int, len(all))}
	parts := make([]string, 0, 2*len(all))
	for i, c := range all {
		v.at[c.Slug] = i
		parts = append(parts, c.Slug+" "+c.Family, c.Digest())
	}
	v.digest = digest(parts)
	return v
})

// All is the vocabulary, each broad concept before its children.
func All() []Concept { return load().all }

// Digest identifies the whole vocabulary.
func Digest() string { return load().digest }

// Find is the concept of a slug.
func Find(slug string) (Concept, bool) {
	i, ok := load().at[slug]
	if !ok {
		return Concept{}, false
	}
	return load().all[i], true
}

func parse(text string) ([]Concept, error) {
	var out []Concept
	family := ""
	for n, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) == "" || line[0] == '#' {
			continue
		}
		fields := strings.Split(line, "|")
		if len(fields) != 3 {
			return nil, fmt.Errorf("vocabulary line %d: %d fields", n+1, len(fields))
		}
		c := Concept{En: strings.TrimSpace(fields[0]), Zh: strings.TrimSpace(fields[1])}
		c.Slug = strings.Join(strings.FieldsFunc(strings.ToLower(c.En), func(r rune) bool {
			return r == ' ' || r == '\'' || r == '-'
		}), "-")
		if line[0] != ' ' {
			family = c.Slug
		}
		if c.Family = family; family == "" {
			return nil, fmt.Errorf("vocabulary line %d: a child before any broad concept", n+1)
		}
		c.Prompts = prompts(strings.Split(strings.ToLower(fields[2]), ";"))
		out = append(out, c)
	}
	return out, nil
}

// prompts phrases what a concept looks like: every phrase in the sentence the
// model documents, and the first ones in others until there are three.
func prompts(phrases []string) []string {
	var out []string
	for _, form := range []string{"this is a photo of %s.", "a photo of %s.", "%s"} {
		for _, p := range phrases {
			if form != "this is a photo of %s." && len(out) >= 3 {
				return out
			}
			out = append(out, fmt.Sprintf(form, strings.TrimSpace(p)))
		}
	}
	return out
}
