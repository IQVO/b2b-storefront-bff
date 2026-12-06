package composition

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestDiffLines(t *testing.T) {
	cur := []Line{{"a", 1}, {"b", 2}, {"c", 3}}
	des := []Line{{"d", 4}, {"b", 2}, {"c", 5}, {"a", 1}, {"e", 1}}
	got := DiffLines(cur, des)
	want := LineOps{Remove: nil, Set: []Line{{"c", 5}}, Add: []Line{{"d", 4}, {"e", 1}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ops = %+v, want %+v", got, want)
	}
	got = DiffLines(cur, []Line{{"b", 2}})
	if !reflect.DeepEqual(got, LineOps{Remove: []string{"a", "c"}}) {
		t.Fatalf("remove ops = %+v", got)
	}
	got = DiffLines(cur, nil)
	if !reflect.DeepEqual(got.Remove, []string{"a", "b", "c"}) || len(got.Set) != 0 || len(got.Add) != 0 {
		t.Fatalf("clear ops = %+v", got)
	}
}

func TestDiffLinesSortsEveryList(t *testing.T) {
	got := DiffLines([]Line{{"z", 1}, {"x", 1}, {"y", 1}, {"p", 1}, {"q", 1}}, []Line{{"p", 2}, {"q", 2}, {"n", 1}, {"m", 1}})
	if !reflect.DeepEqual(got.Remove, []string{"x", "y", "z"}) ||
		!reflect.DeepEqual(got.Set, []Line{{"p", 2}, {"q", 2}}) ||
		!reflect.DeepEqual(got.Add, []Line{{"m", 1}, {"n", 1}}) {
		t.Fatalf("ops = %+v", got)
	}
	rev := DiffLines([]Line{{"q", 1}, {"p", 1}}, []Line{{"q", 2}, {"p", 2}})
	if !reflect.DeepEqual(rev.Set, []Line{{"p", 2}, {"q", 2}}) {
		t.Fatalf("set not sorted: %+v", rev.Set)
	}
}

func TestLineOpsEmpty(t *testing.T) {
	if !DiffLines([]Line{{"a", 1}}, []Line{{"a", 1}}).Empty() {
		t.Fatal("identical carts need no operation")
	}
	for _, o := range []LineOps{{Remove: []string{"a"}}, {Set: []Line{{"a", 1}}}, {Add: []Line{{"a", 1}}},
		{Remove: []string{"a"}, Set: []Line{{"a", 1}}}, {Set: []Line{{"a", 1}}, Add: []Line{{"b", 1}}}, {Remove: []string{"a"}, Add: []Line{{"b", 1}}}} {
		if o.Empty() {
			t.Fatalf("%+v reported empty", o)
		}
	}
}

func TestValidateLines(t *testing.T) {
	many := make([]Line, 0, MaxCartLines+1)
	for i := 0; i <= MaxCartLines; i++ {
		many = append(many, Line{CatalogItemID: "sku-" + strings.Repeat("x", i%5) + string(rune('a'+i%26)) + string(rune('a'+i/26)), Quantity: 1})
	}
	cases := []struct {
		name  string
		lines []Line
		ok    bool
	}{
		{"empty is valid", nil, true},
		{"one line", []Line{{"sku-1", 1}}, true},
		{"max quantity", []Line{{"sku-1", MaxLineQuantity}}, true},
		{"quantity zero", []Line{{"sku-1", 0}}, false},
		{"quantity over the cap", []Line{{"sku-1", MaxLineQuantity + 1}}, false},
		{"negative quantity", []Line{{"sku-1", -1}}, false},
		{"empty id", []Line{{"", 1}}, false},
		{"id with a slash", []Line{{"a/b", 1}}, false},
		{"id of 64 characters", []Line{{strings.Repeat("a", 64), 1}}, true},
		{"id of 65 characters", []Line{{strings.Repeat("a", 65), 1}}, false},
		{"duplicate id", []Line{{"sku-1", 1}, {"sku-1", 2}}, false},
		{"too many lines", many, false},
		{"exactly the cap", many[:MaxCartLines], true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := ValidateLines(c.lines)
			if (err == nil) != c.ok {
				t.Fatalf("err = %v, want ok=%v", err, c.ok)
			}
			if err != nil && !errors.Is(err, ErrInvalid) {
				t.Fatalf("err = %v is not ErrInvalid", err)
			}
		})
	}
}
