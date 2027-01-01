package lumen

import (
	"slices"
	"testing"
	"time"
)

func offers(nodeID, contract, model string) Node {
	return Node{ID: nodeID, Described: true, Offerings: []Offering{{Contract: contract, Model: model}}}
}

func TestServers(t *testing.T) {
	nodes := []Node{
		offers("a", ContractEmbedImage, "siglip"), offers("b", ContractEmbedImage, "clip"), offers("c", ContractOCR, "ocr"),
		{ID: "d", Described: true, Problem: "old", Offerings: []Offering{{Contract: ContractEmbedImage, Model: "siglip"}}},
	}
	if got := Servers(nodes, TaskSemanticImageEmbed, ModelRef{ID: "siglip"}); !slices.Equal(got, []string{"a"}) {
		t.Errorf("servers of siglip %v", got)
	}
	if got := Servers(nodes, TaskSemanticImageEmbed, ModelRef{}); !slices.Equal(got, []string{"a", "b"}) {
		t.Errorf("servers of any model %v", got)
	}
}

func TestMeter(t *testing.T) {
	start := time.Date(2026, 1, 2, 3, 0, 0, 0, time.UTC)
	m := NewMeter(start)
	rate := func(node string, now time.Time) float64 {
		r := m.Rate(node, now)
		if r == nil {
			return -1
		}
		return *r
	}
	if got := rate("a", start); got != 0 {
		t.Errorf("an idle node finishes %v", got)
	}
	for i := range 30 {
		now := start.Add(time.Duration(i) * 2 * time.Second)
		m.Finished([]string{"a"}, TaskSemanticImageEmbed, now)
		if i < 10 {
			m.Finished([]string{"a"}, TaskOCR, now)
		}
	}
	// 30 assets in the first two minutes: the busiest task, not the sum.
	if got := rate("a", start.Add(2*time.Minute)); got != 15 {
		t.Errorf("rate %v, want 15", got)
	}
	if got := rate("a", start.Add(4*time.Minute+30*time.Second)); got >= 7 || got <= 6 {
		t.Errorf("rate %v after four and a half minutes", got)
	}
	if got := rate("a", start.Add(10*time.Minute)); got != 0 {
		t.Errorf("old work still counts: %v", got)
	}
	// A steady node's rate is steady, wherever in the minute it is asked.
	steady := NewMeter(start)
	for i := range 20 * 60 {
		now := start.Add(time.Duration(i) * time.Second)
		steady.Finished([]string{"a"}, TaskSemanticImageEmbed, now)
		if i < 120 || i%7 != 0 {
			continue
		}
		if got := *steady.Rate("a", now); got < 59 || got > 61 {
			t.Fatalf("rate %v after %d seconds at 60 a minute", got, i)
		}
	}
	// Work two nodes could have done is neither's.
	at := start.Add(20 * time.Minute)
	m.Finished([]string{"a", "b"}, TaskSemanticImageEmbed, at)
	if rate("a", at) != -1 || rate("b", at) != -1 || rate("c", at) != 0 {
		t.Errorf("rates %v, %v, %v", rate("a", at), rate("b", at), rate("c", at))
	}
	if got := rate("b", at.Add(RateWindow)); got != 0 {
		t.Errorf("rate %v once the shared work is old", got)
	}
}
