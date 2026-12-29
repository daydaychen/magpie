package provider

import (
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/plugin"
)

// A plugin's model has a price only when the plugin gives one: a plan's
// models come priced 0, as OpenCode prices a model it has none for, and a
// 0 would make them the cheapest to pick. Whether it takes images is said
// when the plugin said it.
func TestPluginCatalogPriceAndImages(t *testing.T) {
	type cost = plugin.Cost
	pp := plugin.Provider{ID: "fakeco", Models: []plugin.Model{
		{ID: "plan", Cost: &cost{}, Image: true, ImageSaid: true},
		{ID: "priced", Cost: &cost{Input: 1, Output: 2}, ImageSaid: true},
		{ID: "unsaid", Cost: &cost{}},
	}}
	got := map[string]catalog.Model{}
	for _, m := range pluginCatalog(pp) {
		got[m.ID] = m
	}
	if p := got["plan"].Price; p != nil {
		t.Errorf("a plan's model priced %+v", *p)
	}
	if p := got["priced"].Price; p == nil || p.Input != 1 || p.Output != 2 {
		t.Errorf("a priced model's price: %+v", p)
	}
	if in := got["plan"].ImageInput; in == nil || !*in {
		t.Errorf("a model said to take images: %v", in)
	}
	if in := got["priced"].ImageInput; in == nil || *in {
		t.Errorf("a model said to take none: %v", in)
	}
	if in := got["unsaid"].ImageInput; in != nil {
		t.Errorf("a model not said of: %v", *in)
	}
}

// A plugin's word on what its model takes stands whether or not it spoke
// of images (Command Code's plans, #4436): it is the plugin's own word
// that counts (InputsSaid), not the host's default for a model nothing
// was said of, whose input is text alone whether the model takes it or
// not (#1595).
func TestPluginCatalogInputModalities(t *testing.T) {
	pp := plugin.Provider{ID: "fakeco", Models: []plugin.Model{
		{ID: "text-only", Inputs: []string{"text"}, InputsSaid: true},
		{ID: "said-image", Image: true, ImageSaid: true, Inputs: []string{"text", "image"}, InputsSaid: true},
		// the host's word on a model the plugin said nothing of, as the
		// host sends it: inputs listed, none of it the plugin's
		{ID: "host-default", Inputs: []string{"text"}},
	}}
	got := map[string]catalog.Model{}
	for _, m := range pluginCatalog(pp) {
		got[m.ID] = m
	}
	if in := got["text-only"].InputModalities; !slices.Equal(in, []string{"text"}) {
		t.Errorf("a model said text alone: input modalities %v, want [text]", in)
	}
	if in := got["said-image"].InputModalities; !slices.Equal(in, []string{"text", "image"}) {
		t.Errorf("a model said text and image: input modalities %v, want [text image]", in)
	}
	if in := got["host-default"].InputModalities; in != nil {
		t.Errorf("a model the host alone spoke of: input modalities %v, want none", in)
	}
}
