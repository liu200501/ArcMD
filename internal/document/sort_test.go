package document

import (
	"strings"
	"testing"
)

func column(t *Block, col int) string {
	var out []string
	for _, r := range t.Children {
		out = append(out, r.Children[col].Text())
	}
	return strings.Join(out, ",")
}

func TestSortTable(t *testing.T) {
	table := DelimitedTable([][]string{{"名称", "数量"}, {"file 10", "3"}, {"File 2", "12"}, {"", "1,000"}, {"apple", ""}})
	d := New()
	d.Blocks = []*Block{table}
	e := NewEngine(d)
	e.SortTable(table.ID, 0, false)
	if got := column(e.Doc.Blocks[0], 0); got != "名称,apple,File 2,file 10," {
		t.Fatal(got)
	}
	e.SortTable(table.ID, 1, true)
	if got := column(e.Doc.Blocks[0], 1); got != "数量,1,000,12,3," {
		t.Fatal("numbers by value, empty last", got)
	}
	e.Undo()
	if got := column(e.Doc.Blocks[0], 0); got != "名称,apple,File 2,file 10," {
		t.Fatal("undo", got)
	}
	e.Doc.Blocks[0].Children[1].Children[0].ColSpan = 2
	e.Doc.Blocks[0].Children[1].Children[1].Runs = nil
	if e.Doc.CanSortTable(table.ID) {
		t.Fatal("merged cells keep their rows")
	}
}

func TestSortTableCommas(t *testing.T) {
	for _, tc := range []struct{ name, cells, want string }{
		{"decimal comma", "12|1,5|3,25|-0,5|0,125", "-0,5|0,125|1,5|3,25|12"},
		{"long decimal comma", "3,14159|3,2|1,23456", "1,23456|3,14159|3,2"},
		{"three decimal places", "1234,567|2,500|999,250", "2,500|999,250|1234,567"},
		{"mixed precision", "1,5|1,234|2", "1,234|1,5|2"},
		{"ambiguous groups", "2,500|12|1,000", "12|1,000|2,500"},
		{"decimal exponent", "2000|1,5e3|999", "999|1,5e3|2000"},
		{"thousands", "1,000|12|1,234,567|1,000.5|999.5", "12|999.5|1,000|1,000.5|1,234,567"},
		{"decimal point", "12|1.5|3.25", "1.5|3.25|12"},
	} {
		rows := [][]string{{"n"}}
		for _, cell := range strings.Split(tc.cells, "|") {
			rows = append(rows, []string{cell})
		}
		table := DelimitedTable(rows)
		d := New()
		d.Blocks = []*Block{table}
		e := NewEngine(d)
		e.SortTable(table.ID, 0, false)
		var got []string
		for _, r := range e.Doc.Blocks[0].Children[1:] {
			got = append(got, r.Children[0].Text())
		}
		if strings.Join(got, "|") != tc.want {
			t.Errorf("%s: got %s, want %s", tc.name, strings.Join(got, "|"), tc.want)
		}
	}
}

func TestCompareNaturalText(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		want int
	}{
		{"2026-9", "2026-12", -1},
		{"第2章第9节", "第02章第10节", -1},
		{"第９章", "第12章", -1},
		{"第０2章", "第2章", 0},
		{"1.2", "1.10", -1},
		{"file 2", "File 002", 0},
		{"Note 0", "Note 0a", -1},
		{"99999999999999999999", "100000000000000000000", -1},
	} {
		if got, rev := CompareNaturalText(tc.a, tc.b), CompareNaturalText(tc.b, tc.a); got != tc.want || rev != -tc.want {
			t.Errorf("comparing %q and %q: got %d and %d, want %d and %d", tc.a, tc.b, got, rev, tc.want, -tc.want)
		}
	}
}

func TestDelimitedTablePadsRaggedRows(t *testing.T) {
	table := DelimitedTable([][]string{{"a", "b", "c"}, {"1"}})
	if len(table.Children[1].Children) != 3 || table.Children[1].Children[0].Text() != "1" {
		t.Fatal("ragged")
	}
	d := New()
	d.Blocks = []*Block{table}
	if err := d.Validate(); err != nil {
		t.Fatal(err)
	}
}
