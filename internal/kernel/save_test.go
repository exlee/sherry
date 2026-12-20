package kernel_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"pgregory.net/rapid"

	"github.com/exlee/sherry/internal/kernel"
	"github.com/exlee/sherry/internal/notebook"
)

// changedBody is the body that the tests save.
const changedBody = "echo changed\n"

const oneCell = "### a:\n"

func readFile(t *rapid.T, path string) string {
	t.Helper()

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	return string(data)
}

// tabs models what each tab has seen of the notebook at path.
type tabs struct {
	k    *kernel.Kernel
	path string
	seen map[string]int
	// unseen has the tabs that miss a change by the file or the other tab.
	unseen map[string]bool
}

func (m *tabs) changedBy(author string) {
	for tab := range m.unseen {
		m.unseen[tab] = m.unseen[tab] || tab != author
	}
}

// save checks that the save passes exactly when tab has seen every change,
// and that a refused save leaves the file as it is.
func (m *tabs) save(t *rapid.T, tab, body string) {
	before := readFile(t, m.path)

	err := m.k.Save(tab, m.seen[tab], []kernel.CellInput{{ID: "c1", Marker: oneCell, Body: body}})
	after := readFile(t, m.path)

	if m.unseen[tab] {
		if !errors.Is(err, kernel.ErrStale) || after != before {
			t.Fatalf("save by %s over an unseen change: error %v, file %q, was %q", tab, err, after, before)
		}

		return
	}

	if got := notebook.Load(after); err != nil || len(got) != 1 || got[0].Body != body {
		t.Fatalf("save by %s of %q: error %v, file %q", tab, body, err, after)
	}

	m.changedBy(tab)
}

// TestSaveNeverOverwritesUnseenChange runs random saves of two tabs and
// random writes to the file.
func TestSaveNeverOverwritesUnseenChange(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	src := oneCell + "echo start\n"

	rapid.Check(t, func(rt *rapid.T) {
		path := filepath.Join(dir, "nb.sh")
		writeFile(t, path, src)

		k := kernel.New(kernel.Config{Path: path}, src)
		defer k.Close()

		model := tabs{k: k, path: path, seen: map[string]int{}, unseen: map[string]bool{"tab1": false, "tab2": false}}

		for step := range rapid.IntRange(1, 12).Draw(rt, "steps") {
			tab := rapid.SampledFrom([]string{"tab1", "tab2"}).Draw(rt, "tab")
			body := "echo " + strconv.Itoa(step) + "\n"

			switch rapid.SampledFrom([]string{"write", "look", "save"}).Draw(rt, "action") {
			case "write":
				writeFile(t, path, oneCell+body)
				model.changedBy("")
			case "look":
				if err := k.Reload(); err != nil {
					rt.Fatal(err)
				}

				model.seen[tab], model.unseen[tab] = k.Snapshot().Rev, false
			case "save":
				model.save(rt, tab, body)
			}
		}
	})
}

// linkChain makes a script in a new directory and one to three links that
// lead to it, some relative. The last link is the path to open.
func linkChain(t *testing.T, rt *rapid.T, src string) (string, []string) {
	t.Helper()

	dir := t.TempDir()
	script := filepath.Join(dir, "scripts", "real.sh")

	if err := os.Mkdir(filepath.Dir(script), 0o700); err != nil {
		rt.Fatal(err)
	}

	writeFile(t, script, src)

	links := make([]string, rapid.IntRange(1, 3).Draw(rt, "links"))
	target := script

	for i := range links {
		if rapid.Bool().Draw(rt, "relative") {
			relative, err := filepath.Rel(dir, target)
			if err != nil {
				rt.Fatal(err)
			}

			target = relative
		}

		links[i] = filepath.Join(dir, "link"+strconv.Itoa(i))
		if err := os.Symlink(target, links[i]); err != nil {
			rt.Fatal(err)
		}

		target = links[i]
	}

	return script, links
}

// TestSaveKeepsSymlink checks that a save through links changes the script
// behind them. A link without a target fails. All links stay links.
func TestSaveKeepsSymlink(t *testing.T) {
	t.Parallel()

	src := oneCell + "echo a\n"

	rapid.Check(t, func(rt *rapid.T) {
		script, links := linkChain(t, rt, src)

		k := kernel.New(kernel.Config{Path: links[len(links)-1]}, src)
		defer k.Close()

		gone := rapid.Bool().Draw(rt, "script gone")
		if gone {
			if err := os.Remove(script); err != nil {
				rt.Fatal(err)
			}
		}

		err := k.Save("tab", 0, []kernel.CellInput{{ID: "c1", Marker: oneCell, Body: changedBody}})

		for _, link := range links {
			if info, err := os.Lstat(link); err != nil || info.Mode()&fs.ModeSymlink == 0 {
				rt.Fatalf("%s is no link after the save: %v %v", link, info, err)
			}
		}

		if gone {
			if !errors.Is(err, kernel.ErrLink) {
				rt.Fatalf("save without a script: %v", err)
			}

			return
		}

		saved := readFile(rt, script)
		if got := notebook.Load(saved); err != nil || len(got) != 1 || got[0].Body != changedBody {
			rt.Fatalf("error %v, script holds %q", err, saved)
		}
	})
}
