package operations

import "testing"

func TestIndexDuration(t *testing.T) {
	for _, edges := range []map[string][]string{{"a": {"v"}}, {"v": {"a"}}} {
		g := generationDependencyGraph{nodes: map[string]map[string]any{"v": {"type": "video", "metadata": map[string]any{"durationMs": 3456, "seconds": "9"}}}, incoming: edges}
		p := map[string]string{"audioInstructions": `{"match":true,"lang":"JA"}`}
		if err := matchIndexDuration("a", p, g); err != nil || p["audioInstructions"] != `{"lang":"JA","match":true,"target":3.456}` {
			t.Fatal(p, err)
		}
		g.nodes["v2"] = g.nodes["v"]
		g.incoming["v2"] = []string{"a"}
		if matchIndexDuration("a", p, g) == nil {
			t.Fatal("ambiguous duration accepted")
		}
	}
}
