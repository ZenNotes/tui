package flashcards

import (
	"sort"
	"strings"
)

// IsFieldKey reports whether a frontmatter key is a field of a card page.
// The keys flashcard, tags and folder are not fields. A key that starts
// with "flashcard-" is not a field. The key must be in lower case.
func IsFieldKey(key string) bool {
	if key == "" || key != strings.ToLower(key) {
		return false
	}
	switch key {
	case "flashcard", "tags", "folder":
		return false
	}
	return !strings.HasPrefix(key, "flashcard-")
}

// IndexKey is one field key of the index.
type IndexKey struct {
	Key    string // lower-case field key
	Count  int    // card pages that have the key
	Values []IndexValue
}

// IndexValue is one value of a field key.
type IndexValue struct {
	Value string // the spelling of the first page that the scan finds
	Count int    // card pages that have the value, in any case
}

// FieldIndex counts the card pages of the deck for each field key and each
// value. Keys and values are in order, most used first. Equal counts keep
// the order of first use.
func FieldIndex(d Deck) []IndexKey {
	var keys []IndexKey
	kIdx := map[string]int{}
	vIdx := map[string]map[string]int{}
	done := map[string]bool{}
	for _, c := range d.Cards {
		if done[c.Path] {
			continue
		}
		done[c.Path] = true
		fields := d.pages[c.Path].Fields
		names := make([]string, 0, len(fields))
		for k := range fields {
			names = append(names, k)
		}
		sort.Strings(names)
		for _, k := range names {
			if !IsFieldKey(k) {
				continue
			}
			seen := map[string]bool{}
			var vals []string
			for _, v := range fields[k] {
				v = strings.TrimSpace(v)
				if low := strings.ToLower(v); v != "" && !seen[low] {
					seen[low] = true
					vals = append(vals, v)
				}
			}
			if len(vals) == 0 {
				continue
			}
			i, ok := kIdx[k]
			if !ok {
				i = len(keys)
				kIdx[k] = i
				vIdx[k] = map[string]int{}
				keys = append(keys, IndexKey{Key: k})
			}
			keys[i].Count++
			for _, v := range vals {
				low := strings.ToLower(v)
				j, ok := vIdx[k][low]
				if !ok {
					j = len(keys[i].Values)
					vIdx[k][low] = j
					keys[i].Values = append(keys[i].Values, IndexValue{Value: v})
				}
				keys[i].Values[j].Count++
			}
		}
	}
	sort.SliceStable(keys, func(i, j int) bool { return keys[i].Count > keys[j].Count })
	for i := range keys {
		vs := keys[i].Values
		sort.SliceStable(vs, func(a, b int) bool { return vs[a].Count > vs[b].Count })
	}
	return keys
}
