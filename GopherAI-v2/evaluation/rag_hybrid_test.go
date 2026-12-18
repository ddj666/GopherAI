package evaluation

import "testing"

func TestHybridBaseline(t *testing.T) {
	seen := map[string]string{}
	for _, split := range []string{"dev", "test", "all"} {
		r, err := RunHybridBaseline(split)
		if err != nil {
			t.Fatal(err)
		}
		if split == "all" {
			if r.Dataset != "1298a08b5b96cfe736cd62d517d9dbe00bcdeeb568308f5902283b9a188446a8" {
				t.Fatal("固定资料或题目变化，需重新核对基线")
			}
			if len(r.Cases) != 100 || r.NoAnswer.Total != 14 {
				t.Fatal("完整集规模错误")
			}
			continue
		}
		counts := map[string]int{}
		for _, c := range r.Cases {
			counts[c.Category]++
			for _, f := range c.Documents {
				if prior := seen[f]; prior != "" && prior != split {
					t.Fatal("资料跨组", f)
				}
				seen[f] = split
			}
		}
		for k, n := range map[string]int{"semantic": 6, "spoken": 4, "multi": 4, "similar": 4, "term": 3, "long": 3, "absent": 4, "version": 2} {
			if counts[k] != n {
				t.Fatal(split, k)
			}
		}
		if r.NoAnswer.Total != 4 || r.CompleteEvidence.Total != 6 {
			t.Fatal("证据分母异常")
		}
		other := r
		other.Dataset = "changed"
		if r.Compare(other) == nil {
			t.Fatal("跨指纹比较")
		}
	}
}
