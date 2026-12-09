package main

import (
	"errors"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func issue(key, status string) Issue {
	var i Issue
	i.Key = key
	i.Fields.Status.ID = status
	return i
}

func TestGroupAndTransition(t *testing.T) {
	cols := []Column{{"To Do", []string{"1"}}, {"Doing", []string{"3", "4"}}, {"Done", []string{"5"}}}
	lanes := group(cols, []Issue{issue("A", "1"), issue("B", "4"), issue("C", "99"), issue("D", "3")})
	if len(lanes[0]) != 1 || len(lanes[1]) != 2 || len(lanes[2]) != 0 || lanes[1][1].Key != "D" {
		t.Fatalf("bad grouping: %+v", lanes)
	}

	ts := []Transition{{ID: "11", To: struct{ ID, Name string }{"1", "To Do"}}, {ID: "21", To: struct{ ID, Name string }{"4", "Review"}}}
	if tr, ok := findTransition(ts, cols[1].Statuses); !ok || tr.ID != "21" {
		t.Fatalf("want transition 21, got %+v %v", tr, ok)
	}
	if _, ok := findTransition(ts, cols[2].Statuses); ok {
		t.Fatal("expected no transition into Done")
	}
}

func TestCard(t *testing.T) {
	is := issue("CHK-1", "1")
	is.Fields.Summary = "a fairly long summary that must wrap"
	is.Fields.Assignee = &Named{DisplayName: "Ada Byron Lovelace"}
	c := card(is, 14, true)
	if c[0] != "CHK-1       AL" || len(c) < 3 {
		t.Fatalf("bad card: %q", c)
	}
	for _, l := range c {
		if len([]rune(l)) != 14 {
			t.Fatalf("line not padded to width: %q", l)
		}
	}
}

func TestSameHeight(t *testing.T) {
	short := func(k string) Issue { i := issue(k, "1"); i.Fields.Summary = "x"; return i }
	long := func(k string) Issue {
		i := issue(k, "1")
		i.Fields.Summary = "a summary long enough to wrap onto several lines"
		return i
	}
	// width 40 over 2 lanes → 16-wide cards. Short cards are 2 lines, long ones 4+.
	m := model{w: 40, h: 40, row: []int{3, 0}}
	m.b.lanes = [][]Issue{
		{short("A"), short("B"), short("C"), short("D")}, // D's top at y=9
		{long("E"), long("F"), long("G")},                // F covers y=9
	}
	if got := m.sameHeight(1); got != 1 {
		t.Fatalf("want F (1), got %d", got)
	}
	m.col, m.row = 1, []int{0, 2} // G's top is lower than any card in lane 0 → last card
	if got := m.sameHeight(0); got != 3 {
		t.Fatalf("want D (3), got %d", got)
	}
}

func TestApprovals(t *testing.T) {
	var pr PR
	if approvals(pr) != "" {
		t.Fatal("no reviewers should render nothing")
	}
	pr.Reviewers = []Reviewer{{"Ada", true}, {"Bob", false}}
	if got := approvals(pr); !strings.HasPrefix(got, "1/2 approved") || !strings.Contains(got, "· Bob") {
		t.Fatalf("bad approvals: %q", got)
	}
}

func TestFilter(t *testing.T) {
	for q, want := range map[string]string{" 123 ": "CHK-123", "abc-9": "ABC-9", "login": "", "": "", "CHK-": ""} {
		if got := ticketKey("chk", q); got != want {
			t.Fatalf("ticketKey(%q) = %q, want %q", q, got, want)
		}
	}
	titled := func(k, s string) Issue { i := issue(k, "1"); i.Fields.Summary = s; return i }
	m := model{cfg: Config{Project: "CHK"}, row: []int{0, 0}}
	m.all = [][]Issue{
		{titled("CHK-1", "Fix Login page")},
		{titled("CHK-2", "cleanup"), titled("CHK-42", "Login redirect")},
	}
	m.all[0][0].Fields.Assignee = &Named{DisplayName: "Ada Lovelace"}
	m.all[1][1].Fields.Assignee = &Named{DisplayName: "Bob Smith"}
	m.filter("")
	type step struct {
		keys  []string
		shown []string
	}
	var tm tea.Model = m
	for _, st := range []step{
		{[]string{"/", "l", "o", "g"}, []string{"CHK-1", "CHK-42"}}, // title, case-insensitive, live
		{[]string{"enter"}, []string{"CHK-1", "CHK-42"}},            // filter sticks
		{[]string{"/", "backspace", "backspace", "backspace", "4", "2", "enter"}, []string{"CHK-42"}},
		{[]string{"esc"}, []string{"CHK-1", "CHK-2", "CHK-42"}}, // cleared
		{[]string{"*"}, []string{"CHK-2"}},                      // cursor on unassigned CHK-2
		{[]string{"esc", "h", "*"}, []string{"CHK-1"}},          // Ada's
		{[]string{"esc", "/", "@", "b", "s", "enter"}, []string{"CHK-42"}},
		{[]string{"esc", "/", "@", "b"}, nil}, // initials match exactly, not as a prefix
		{[]string{"esc", "esc"}, []string{"CHK-1", "CHK-2", "CHK-42"}},
	} {
		for _, k := range st.keys {
			tm, _ = tm.(model).key(k)
		}
		var shown []string
		for _, lane := range tm.(model).b.lanes {
			for _, is := range lane {
				shown = append(shown, is.Key)
			}
		}
		if strings.Join(shown, ",") != strings.Join(st.shown, ",") {
			t.Fatalf("after %v: shown %v, want %v", st.keys, shown, st.shown)
		}
	}
	// 42 filtered: cursor hopped out of the now-empty first lane
	tm, _ = tm.(model).key("/")
	for _, k := range []string{"4", "2"} {
		tm, _ = tm.(model).key(k)
	}
	if tm.(model).col != 1 {
		t.Fatal("cursor should move to the lane with the match")
	}
	// a number that isn't on the board is fetched from Jira
	tm, _ = tm.(model).key("esc")
	tm, _ = tm.(model).key("/")
	var cmd tea.Cmd
	for _, k := range []string{"9", "9", "enter"} {
		tm, cmd = tm.(model).key(k)
	}
	if !tm.(model).busy || cmd == nil || tm.(model).query != "" {
		t.Fatal("expected CHK-99 to be loaded from Jira with the filter cleared")
	}
}

func TestMoveMode(t *testing.T) {
	m := model{w: 60, h: 40, row: []int{0, 0, 0}}
	m.b.cols = []Column{{Name: "To Do"}, {Name: "Doing"}, {Name: "Done"}}
	m.all = [][]Issue{{issue("A", "1"), issue("B", "1")}, {issue("C", "3")}, {}}
	m.filter("")
	press := func(m model, keys ...string) (model, tea.Cmd) {
		var tm tea.Model = m
		var cmd tea.Cmd
		for _, k := range keys {
			tm, cmd = tm.(model).key(k)
		}
		return tm.(model), cmd
	}
	keys := func(m model) string {
		var s []string
		for _, lane := range m.b.lanes {
			var l []string
			for _, is := range lane {
				l = append(l, is.Key)
			}
			s = append(s, strings.Join(l, ""))
		}
		return strings.Join(s, "|")
	}

	// carry A across two lanes, then up and down within Doing
	got, _ := press(m, "m", "l", "l")
	if keys(got) != "B|C|A" || got.col != 2 {
		t.Fatalf("after m l l: %s col %d", keys(got), got.col)
	}
	got, _ = press(got, "h", "G", "g", "g")
	if keys(got) != "B|AC|" || got.row[1] != 0 {
		t.Fatalf("after h G gg: %s row %d", keys(got), got.row[1])
	}
	got, _ = press(got, "j")
	if keys(got) != "B|CA|" || got.row[1] != 1 {
		t.Fatalf("after j: %s", keys(got))
	}

	// esc puts everything back
	back, _ := press(got, "esc")
	if keys(back) != "AB|C|" || back.col != 0 || back.row[0] != 0 || back.grab != nil {
		t.Fatalf("esc should restore: %s", keys(back))
	}

	// enter sends it; dropping where it started sends nothing
	if got, cmd := press(got, "enter"); !got.busy || cmd == nil || got.grab != nil {
		t.Fatal("enter should send the move to Jira")
	}
	if got, cmd := press(m, "m", "j", "k", "enter"); got.busy || cmd != nil {
		t.Fatal("no-op drop should not call Jira")
	}
}

func TestMessageClears(t *testing.T) {
	m := model{busy: true, msg: "reloading…"}
	tm, cmd := m.Update(boardMsg{err: errors.New("boom")})
	if tm.(model).msg != "boom" || cmd == nil {
		t.Fatal("a settled message should schedule its own clear")
	}
	if tm, _ = tm.Update(clearMsg("older")); tm.(model).msg != "boom" {
		t.Fatal("a stale clear shouldn't hide a newer message")
	}
	if tm, _ = tm.Update(clearMsg("boom")); tm.(model).msg != "" {
		t.Fatal("message should clear")
	}
}

func TestWiki(t *testing.T) {
	in := "h2. Steps\n* see [the docs|https://x.io] *now*\n** run {{make}} _twice_ in snake_case_name\n{code:go}\n* not a bullet\n{code}\n- dash\n# one\n## one.one\n# two\n||Key||Status||\n|CHK-1|[done|https://y.io]|\n\n# again\n* a long bullet that has to wrap and wrap again past forty columns"
	want := "Steps\n  • see the docs https://x.io now\n    • run make twice in snake_case_name\n────\n  * not a bullet\n────\n  • dash\n  1. one\n    1. one.one\n  2. two\n" +
		"Key   │ Status\nCHK-1 │ done https://y.io\n\n  1. again\n  • a long bullet that has to wrap and\n    wrap again past forty columns"
	if got := wiki(in, 40); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}
