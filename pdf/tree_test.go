package pdf

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// treeFile writes a page tree: "2 /Count 1: 3 51; 3: 52" is node 2, with that key and those kids, and node 3. From 50 on, the
// numbers are pages, as wide as their number.
func treeFile(tree string) []byte {
	f := newFile()
	f.obj(1, "<< /Type /Catalog /Pages 2 0 R >>")
	for _, node := range strings.Split(tree, ";") {
		head, kids, _ := strings.Cut(node, ":")
		var n int
		fmt.Sscan(head, &n)
		_, keys, _ := strings.Cut(strings.TrimSpace(head), " ")
		if k := strings.Fields(kids); len(k) > 0 {
			keys += " /Kids [" + strings.Join(k, " 0 R ") + " 0 R]"
		}
		if !strings.Contains(keys, "/Type") {
			keys += " /Type /Pages"
		}
		f.obj(n, "<< "+keys+" >>")
	}
	for n := 50; n < 60; n++ {
		f.obj(n, fmt.Sprintf("<< /Type /Page /MediaBox [0 0 %d 50] >>", n))
	}
	var all []int
	for n := range f.at {
		all = append(all, n)
	}
	return f.end(f.table("", all...))
}

// The pages are the leaves of the tree, in order, whatever its nodes say that they have.
func TestPageTree(t *testing.T) {
	for name, c := range map[string]struct{ tree, pages string }{
		"right":                    {"2 /Count 3: 3 53; 3 /Count 2: 51 52", "51 52 53"},
		"root counts too few":      {"2 /Count 1: 51 52 53", "51 52 53"},
		"root counts too few of 2": {"2 /Count 2: 51 52 53", "51 52 53"},
		"root counts too many":     {"2 /Count 9: 51 52", "51 52"},
		"root without count":       {"2: 51 52", "51 52"},
		"node without count":       {"2 /Count 3: 3 53; 3: 51 52", "51 52 53"},
		"node with no pages":       {"2 /Count 3: 3 53; 3 /Count 0: 51 52", "51 52 53"},
		"node with too few":        {"2 /Count 3: 3 53; 3 /Count 1: 51 52", "51 52 53"},
		"both with too few":        {"2 /Count 2: 3 53; 3 /Count 1: 51 52", "51 52 53"},
		"node with too many":       {"2 /Count 3: 3 53; 3 /Count 5: 51 52", "51 52 53"},
		"less than none":           {"2 /Count 3: 3 53; 3 /Count -2: 51 52", "51 52 53"},
		"not a number":             {"2 /Count 3: 3 53; 3 /Count (2): 51 52", "51 52 53"},
		"wrong below":              {"2 /Count 4: 3 54; 3 /Count 3: 4 53; 4 /Count 1: 51 52", "51 52 53 54"},
		"empty node":               {"2 /Count 2: 3 51 4 52; 3 /Count 0:; 4 /Count 0 /Kids []:", "51 52"},
		"the root in itself":       {"2 /Count 2: 2 51 2 52 2", "51 52"},
		"a parent in its kid":      {"2 /Count 3: 3 53; 3 /Count 2: 51 2 52", "51 52 53"},
		"a node twice":             {"2: 3 3; 3: 51 52", "51 52 51 52"},
		"only the root":            {"2 /Count 1: 2", ""},
		"node typed as a page":     {"2 /Count 3: 3 53; 3 /Type /Page /Count 2: 51 52", "51 52 53"},
		"page typed as a node":     {"2 /Count 3: 51 3 52; 3 /MediaBox [0 0 30 50] /Contents 9 0 R:", "51 30 52"},
		"page with kids":           {"2 /Count 2: 3 52; 3 /Type /Page /MediaBox [0 0 30 50] /Contents 9 0 R: 51", "30 52"},
		"key with a code":          {"2 /C#6Funt 3 /K#69ds [3 0 R 53 0 R]:; 3 /Type /P#61ges /K#69ds [51 0 R 52 0 R]:", "51 52 53"},
	} {
		d, err := AbrirDatos(treeFile(c.tree))
		if err != nil {
			t.Fatal(name, err)
		}
		want := strings.Fields(c.pages)
		for i := 0; i <= len(want); i++ {
			got := ""
			if p, err := d.Pagina(i + 1); err == nil {
				got = fmt.Sprint(p.MediaBox[2])
			}
			if i == len(want) && got != "" || i < len(want) && got != want[i] {
				t.Errorf("%s: page %d is %q, want %s", name, i+1, got, c.pages)
			}
		}
	}
}

func TestPageCount(t *testing.T) {
	for tree, want := range map[string]int{
		"2 /Count 3: 3 53; 3 /Count 2: 51 52": 3,
		"2 /Count 1: 51 52 53":                3,
		"2: 3 53; 3 /Count 0: 51 52":          3,
		"2 /Count 5000: 2":                    5000,
		"2: 2":                                0,
	} {
		d, err := AbrirDatos(treeFile(tree))
		if err != nil {
			t.Fatal(tree, err)
		}
		if n := d.NumPaginas(); n != want {
			t.Errorf("%s: %d pages, want %d", tree, n, want)
		}
	}
}

// Trees that go round, or that branch again and again into the same nodes, end at once.
func TestPageTreeEnds(t *testing.T) {
	doubling := "2: 3 3 51"
	for n := 3; n < 49; n++ {
		doubling += fmt.Sprintf("; %d: %d %d", n, n+1, n+1)
	}
	for name, c := range map[string]struct {
		tree  string
		width float64
	}{
		"the root ends in itself": {"2 /Count 5000:" + strings.Repeat(" 3", 5000) + " 2; 3 /Count 0 /Kids []:", 0},
		"each node twice":         {doubling + "; 49 /Kids []:", 51},
	} {
		d, err := AbrirDatos(treeFile(c.tree))
		if err != nil {
			t.Fatal(name, err)
		}
		done := make(chan float64, 1)
		go func() {
			p, err := d.Pagina(1)
			if err != nil {
				done <- 0
				return
			}
			done <- p.MediaBox[2]
		}()
		select {
		case w := <-done:
			if w != c.width {
				t.Errorf("%s: a page %v wide, want %v", name, w, c.width)
			}
		case <-time.After(3 * time.Second):
			t.Errorf("%s: it does not end", name)
		}
	}
}

// The keys of a page can be written with codes too.
func TestPageKeysWithCodes(t *testing.T) {
	f := newFile()
	f.obj(1, "<< /Type /Catalog /P#61ges 2 0 R >>")
	f.obj(2, "<< /Type /Pages /Kids [3 0 R] /Count 1 >>")
	f.obj(3, "<< /Type /Page /Parent 2 0 R /Medi#61Box [0 0 200 50] >>")
	if w := widthOf(t, f.end(f.table("", 1, 2, 3))); w != 200 {
		t.Errorf("a page %v wide, want 200", w)
	}
}

// A value in too many arrays is not one, and does not use up the stack.
func TestSkipDeepValue(t *testing.T) {
	deep := strings.Repeat("[", 1<<20) + strings.Repeat("]", 1<<20)
	if i := saltarValor([]byte(deep), 0); i >= 0 {
		t.Errorf("skipped until %d", i)
	}
	if i := saltarValor([]byte("[[<< /A [(a) 1 0 R] >>]] "), 0); i != 24 {
		t.Errorf("skipped until %d, want 24", i)
	}
}
