package response

import (
	"GopherAI/internal/agent/citation"
	"GopherAI/internal/agent/evidence"
	"slices"
)

// DerivedBlock is server-owned. Only terminal values may be displayed;
// verifying ancestors again prevents a stale snapshot from supplying data.
type DerivedBlock struct {
	FactID, Tool, Step, Value, Expression string
	Sources                               []string
}

func TerminalFor(question string, facts []evidence.Fact, blocks []DerivedBlock, refs *citation.Registry) []DerivedBlock {
	if len(blocks) == 0 {
		return nil
	}
	live := map[string][]string{}
	consumed := map[string]bool{}
	origins := map[string]string{}
	consumedSteps := map[string]bool{}
	values := map[string]string{}
	for _, f := range facts {
		switch f.State {
		case evidence.Confirmed:
			if f.SupportsUse(question) && len(f.Quotes(refs.Resolve(f.Source))) > 0 {
				live[f.ID] = []string{f.Source}
			}
		case evidence.Derived:
			var sources []string
			valid := true
			for _, p := range f.Parents {
				ids, ok := live[p]
				if !ok {
					valid = false
					break
				}
				for _, id := range ids {
					if !slices.Contains(sources, id) {
						sources = append(sources, id)
					}
				}
			}
			if !valid {
				continue
			}
			live[f.ID] = sources
			origins[f.ID] = f.OriginStepID
			values[f.ID] = f.Value + f.Unit
			for _, p := range f.Parents {
				consumed[p] = true
				if step := origins[p]; step != "" {
					consumedSteps[step] = true
				}
			}
		}
	}
	seen := map[string]bool{}
	var out []DerivedBlock
	for _, b := range blocks {
		v, ok := values[b.FactID]
		key := b.Step
		if key == "" {
			key = b.FactID
		}
		if !ok || consumed[b.FactID] || seen[key] || consumedSteps[key] || (origins[b.FactID] != "" && origins[b.FactID] != b.Step) {
			continue
		}
		b.Sources = slices.Clone(live[b.FactID])
		b.Value = v
		out = append(out, b)
		seen[key] = true
	}
	return out
}
