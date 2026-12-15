package document

import (
	"container/list"
	"testing"

	"GopherAI/model"
)

func TestSectionCacheSharesLoadsAndEvictsDeletedDocuments(t *testing.T) {
	cache := sectionCache{
		entries: make(map[sectionKey]*list.Element),
		loading: make(map[sectionKey]*sectionLoad),
	}
	first := sectionKey{1, 7, 1}
	other := sectionKey{2, 7, 1}
	_, loading, leader := cache.reserve(first)
	if !leader {
		t.Fatal("first read should start the load")
	}
	_, joined, leader := cache.reserve(first)
	if leader || joined != loading {
		t.Fatal("identical concurrent reads should share the load")
	}
	_, isolated, leader := cache.reserve(other)
	if !leader || isolated == loading {
		t.Fatal("different owners must not share a load")
	}
	sections := []model.DocumentSection{{Text: "original evidence"}}
	cache.publish(first, loading, sections, true, nil)
	got, err := joined.wait(t.Context())
	if err != nil || len(got) != 1 || got[0].Text != sections[0].Text {
		t.Fatalf("shared load=%v err=%v", got, err)
	}
	if got, load, leader := cache.reserve(first); len(got) != 1 || load != nil || leader {
		t.Fatal("completed read should hit the cache")
	}
	cache.remove(first.owner, first.id)
	if _, load, leader := cache.reserve(first); !leader {
		t.Fatal("deleted document remained cached")
	} else {
		cache.remove(first.owner, first.id)
		cache.publish(first, load, sections, true, nil)
	}
	if _, load, leader := cache.reserve(first); !leader {
		t.Fatal("an in-flight read repopulated a deleted document")
	} else {
		cache.publish(first, load, sections, false, nil)
	}
	cache.publish(other, isolated, sections, true, nil)
}
