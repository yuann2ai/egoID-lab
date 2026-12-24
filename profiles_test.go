package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func testProfiles() catalog {
	return catalog{"Default": {Name: "Private", Email: "alice@gmail.com", ID: "GA"}, "Profile 3": {Name: "School", Email: "123@example.ac.kr", ID: "GB"}}
}
func initTest(t *testing.T) (string, baseline) {
	t.Helper()
	dir := t.TempDir()
	if e := initialize(testProfiles(), dir); e != nil {
		t.Fatal(e)
	}
	b, e := load(dir)
	if e != nil {
		t.Fatal(e)
	}
	return dir, b
}
func TestStoredBaselineDoesNotRevealAccounts(t *testing.T) {
	dir, b := initTest(t)
	if len(b.Existing) != 2 {
		t.Fail()
	}
	f := filepath.Join(dir, "baseline.json")
	old, _ := os.ReadFile(f)
	for _, bad := range []string{"@", "Default", "Profile 3", "alice", "School"} {
		if strings.Contains(string(old), bad) {
			t.Fatalf("data leak")
		}
	}
	if initialize(catalog{"Profile 4": {Name: "Other"}}, dir) == nil {
		t.Error("overwrote")
	}
	if now, _ := os.ReadFile(f); !reflect.DeepEqual(now, old) {
		t.Error("changed")
	}
}
func TestLabels(t *testing.T) {
	for mail, expected := range map[string]string{
		"Team.New@gmail.com": "team.new", "name@domain.co.kr": "name(domain)", "20@example.ac.kr": "20(example)", "staff@example.com": "staff(example)", "X@school.edu": "x(school)", "na_me@a.net": "na_me(a)", "not_an_email": "", "a@": "", "../test@example.com": "", "b@c\n.a": "", "x<@bad.z": "", "a@evil.c/m": "", "invalid@bad@corp.com": "",
	} {
		if got := title(mail); got != expected {
			t.Errorf("%q became %q", mail, got)
		}
	}
}
func TestNewOnly(t *testing.T) {
	_, b := initTest(t)
	d := "Profile 20"
	p := profile{Name: "New", Email: "new.person@gmail.com", ID: "GC"}
	c := testProfiles()
	r := evaluate(c, nil, b, nil)
	if len(r.New) != 0 || r.Known != 2 {
		t.Error("first-run import")
	}
	c[d] = p
	r = evaluate(c, nil, b, nil)
	if len(r.New) != 1 || r.New[0].Dir != d || r.New[0].Label != "new.person" {
		t.Fatal("new")
	}
	if m := evaluate(c, catalog{"Profile 4": {Folder: d, From: "chrome"}}, b, nil); m.Linked != 1 || len(m.New) != 0 {
		t.Fatal("duplicate")
	}
	e := catalog{"Default": {Name: "New.Person"}}
	if m := evaluate(c, e, b, nil); m.Held != 1 || len(m.New) != 0 {
		t.Fatal("display name conflict")
	}
	delete(c, d)
	if len(evaluate(c, e, b, nil).New) > 0 {
		t.Fatal("deletion")
	}
	c["Profile 3"] = p
	if len(evaluate(c, nil, b, nil).New) != 0 {
		t.Error("reused folder")
	}
}
func TestConservativeIdentity(t *testing.T) {
	_, b := initTest(t)
	for k, p := range map[string]profile{
		"missing ID": {Email: "new@example.com"}, "bad dir": {ID: "1", Email: "a@x.com"}, "hidden": {ID: "1", Email: "a@x.com", Hidden: true}, "locked": {ID: "1", Email: "a@x.com", Locked: true}, "no mail": {ID: "9"}, "known mail": {ID: "ZZ", Email: "al.i.ce+alias@googlemail.com"}, "same ID": {ID: "GA", Email: "another@gmail.com"},
	} {
		c := testProfiles()
		dir := "Profile 23"
		if k == "bad dir" {
			dir = "../../bad"
		}
		c[dir] = p
		if len(evaluate(c, nil, b, nil).New) > 0 {
			t.Error(k)
		}
	}
	c := testProfiles()
	c["Profile 4"] = profile{Email: "same@example.ac.kr", ID: "GG"}
	c["Profile 5"] = profile{Email: "same@example.com", ID: "GH"}
	if evaluate(c, nil, b, nil).Held != 2 {
		t.Error("name conflict")
	}
	c["Profile 5"] = profile{Email: "same@example.ac.kr", ID: "GF"}
	if evaluate(c, nil, b, nil).Held != 2 {
		t.Error("duplicate mail")
	}
}
func TestBlockedAfterInterruption(t *testing.T) {
	d, b := initTest(t)
	c := testProfiles()
	c["Profile 22"] = profile{Email: "foo@domain.com", ID: "42"}
	key := b.key("Profile 22", c["Profile 22"])
	f := filepath.Join(d, "record-"+key.Account+".json")
	if exclusive(f, key) != nil || exclusive(f, key) == nil {
		t.Fatal("reservation")
	}
	m, e := attempts(d)
	if e != nil {
		t.Fatal(e)
	}
	r := evaluate(c, nil, b, m)
	if r.Review != 1 || len(r.New) != 0 {
		t.Fatal("repeat")
	}
	if os.WriteFile(f, []byte("{}"), 0600) != nil {
		t.Fatal()
	}
	if _, err := attempts(d); err == nil {
		t.Error("damaged state accepted")
	}
}
func TestNewDestination(t *testing.T) {
	c := testProfiles()
	n := testProfiles()
	a := candidate{"Profile 10", "private@example.com", "private(example)", "A1"}
	n["Profile 4"] = profile{From: "chrome", Folder: a.Dir}
	if id, ok := newDestination(c, n, a); id != "Profile 4" || !ok {
		t.Fatal()
	}
	n["Profile 4"] = profile{From: "chrome", Folder: a.Dir, Email: "other@gmail.com"}
	if _, ok := newDestination(c, n, a); ok {
		t.Error("other account")
	}
	n["Profile 4"] = profile{From: "edge", Folder: a.Dir}
	if _, ok := newDestination(c, n, a); ok {
		t.Error("other browser")
	}
	n["Profile 4"] = profile{From: "chrome", Folder: a.Dir}
	n["Default"] = profile{Name: "Changed"}
	if _, ok := newDestination(c, n, a); ok {
		t.Error("existing profile changed")
	}
}
func TestFiles(t *testing.T) {
	d := t.TempDir()
	if _, e := readCatalog(d); e == nil {
		t.Error("missing")
	}
	state := browserState{}
	state.Profile.Info = testProfiles()
	state.Profile.Info["System Profile"] = profile{}
	state.Profile.Info["Guest Profile"] = profile{}
	if err := exclusive(filepath.Join(d, "Local State"), state); err != nil {
		t.Fatal(err)
	}
	c, e := readCatalog(d)
	if e != nil || len(c) != 2 {
		t.Error("special profiles")
	}
	a := candidate{"Profile 3", "123@example.ac.kr", "123(example)", "GB"}
	os.Mkdir(filepath.Join(d, a.Dir), 0700)
	if !os.IsNotExist(osError(filepath.Join(d, a.Dir, "Preferences"))) {
		t.Fatal()
	}
	if checkedSource(d, a) {
		t.Error("no Preferences")
	}
	os.WriteFile(filepath.Join(d, a.Dir, "Preferences"), []byte(`{"account_info":[{"email":"123@example.ac.kr","gaia":"GB"}]}`), 0600)
	if !checkedSource(d, a) {
		t.Error("actual account not recognized")
	}
	a.ID = "GC"
	if checkedSource(d, a) {
		t.Error("wrong id")
	}
	os.WriteFile(filepath.Join(d, "Local State"), []byte("not json"), 0600)
	if _, err := readCatalog(d); err == nil {
		t.Error("broken catalog")
	}
}
func osError(p string) error { _, e := os.Stat(p); return e }

type fakeCLI struct {
	inputs  []string
	args    [][]string
	results []string
}

func (f *fakeCLI) Call(in string, args ...string) (string, error) {
	f.inputs = append(f.inputs, in)
	f.args = append(f.args, args)
	if len(f.results) == 0 {
		return "", nil
	}
	x := f.results[0]
	f.results = f.results[1:]
	return x, nil
}
func TestImportArguments(t *testing.T) {
	f := &fakeCLI{}
	a := candidate{"Profile 20", "staff@example.com", "staff(example)", "S"}
	if importOne(f, a) != nil || !reflect.DeepEqual(f.args[0], []string{"import", "--browser", "chrome", "--profile", "Profile 20", "--no-default"}) {
		t.Fatal("unexpected flags")
	}
	for _, d := range []string{"--clear-existing-profiles", "", "../Profile 1", "Profile 2/../Default", "Guest Profile", "Profile 2 --all", "Default\x00"} {
		a.Dir = d
		if importOne(f, a) == nil {
			t.Error("bad argument")
		}
	}
	if len(f.args) != 1 {
		t.Fatal("extra invocation")
	}
}
func TestCLIResponses(t *testing.T) {
	f := &fakeCLI{results: []string{`{"success":true,"browser_sources":[{"browser_source":"chrome","profiles":[{"dir_name":"Default","email":"a@example.com"}]}]}`, `{"success":true,"browser_sources":[{"browser_source":"edge","profiles":[{"dir_name":"Default"}]}]}`, `{"success":false}`}}
	if x, e := sourceList(f); e != nil || x["Default"] != "a@example.com" {
		t.Error("valid list")
	}
	for i := 0; i < 2; i++ {
		if _, e := sourceList(f); e == nil {
			t.Error("invalid source")
		}
	}
}
func TestSettingsOnly(t *testing.T) {
	v := `{"profiles":[{"id":"Default","name":"Home","isDefault":true}],"spaces":[{"id":21,"profileId":"Default","ownership":"user"}]}`
	after := `{"profiles":[{"id":"Default","name":"Home","isDefault":true},{"id":"Profile 6","name":"Work"}],"spaces":[{"id":21,"profileId":"Default","ownership":"user"}]}`
	var before view
	json.Unmarshal([]byte(v), &before)
	f := &fakeCLI{results: []string{"CTE_VIEW=" + after, "CTE_NAME_OK", "CTE_CLOSED"}}
	a := candidate{"Profile 5", "team@example.com", "team(example)", "5"}
	if rename(f, "Default", a, before) == nil {
		t.Error("renames existing")
	}
	if e := rename(f, "Profile 6", a, before); e != nil {
		t.Fatal(e)
	}
	if len(f.inputs) != 3 || !strings.Contains(f.inputs[1], "chrome://settings/manageProfile") || !strings.Contains(f.inputs[1], "await p.fill") || !strings.Contains(f.inputs[2], "t.finish") || strings.Contains(strings.Join(f.inputs, " "), "@example") {
		t.Error("unsafe script")
	}
	f = &fakeCLI{results: []string{"CTE_VIEW=" + strings.Replace(after, "\"id\":21", "\"id\":22", 1)}}
	if rename(f, "Profile 6", a, before) == nil || len(f.inputs) != 1 {
		t.Fatal("missing space")
	}
}
