package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

func prepareLocal(t *testing.T) loc {
	t.Helper()
	d := t.TempDir()
	l := loc{filepath.Join(d, "fakeChrome"), filepath.Join(d, "fakeEgo"), filepath.Join(d, "private"), ""}
	for _, root := range []string{l.chrome, l.ego} {
		if e := os.Mkdir(root, 0700); e != nil {
			t.Fatal(e)
		}
	}
	c := browserState{}
	c.Profile.Info = testProfiles()
	if e := exclusive(filepath.Join(l.chrome, "Local State"), c); e != nil {
		t.Fatal(e)
	}
	c.Profile.Info = catalog{"Default": {Name: "existing"}}
	if e := exclusive(filepath.Join(l.ego, "Local State"), c); e != nil {
		t.Fatal(e)
	}
	return l
}
func snapshot(t *testing.T, d string) map[string]string {
	t.Helper()
	result := map[string]string{}
	err := filepath.WalkDir(d, func(p string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		raw, e := os.ReadFile(p)
		if e != nil {
			return e
		}
		result[p] = digest(string(raw))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return result
}
func TestReadOnlyLifecycle(t *testing.T) {
	l := prepareLocal(t)
	beforeChrome := snapshot(t, l.chrome)
	beforeEgo := snapshot(t, l.ego)
	if _, e := execute(l, []string{"--check"}); e == nil {
		t.Fatal("missing baseline")
	}
	report, e := execute(l, []string{"--init"})
	if e != nil || report != "baseline=2 chrome=2" {
		t.Fatal("initial")
	}
	b := snapshot(t, l.dir)
	if _, e := execute(l, []string{"--init"}); e != nil || !reflect.DeepEqual(snapshot(t, l.dir), b) {
		t.Fatal("repeat baseline")
	}
	if s, e := execute(l, []string{"--check"}); e != nil || !strings.Contains(s, "eligible=0") {
		t.Error("selection")
	}
	if _, e := execute(l, []string{"--apply"}); e == nil {
		t.Fatal("headless import unexpectedly allowed")
	}
	if _, e := execute(l, nil); e != nil {
		t.Fatal(e)
	}
	if !reflect.DeepEqual(snapshot(t, l.chrome), beforeChrome) || !reflect.DeepEqual(snapshot(t, l.ego), beforeEgo) {
		t.Fatal("browser file changed")
	}
	if !reflect.DeepEqual(snapshot(t, l.dir), b) {
		t.Fatal("inspection state changed")
	}
}
func TestConcurrentReservation(t *testing.T) {
	d := t.TempDir()
	f := filepath.Join(d, "reserve.json")
	var writes atomic.Int32
	var group sync.WaitGroup
	for i := 0; i < 12; i++ {
		group.Add(1)
		go func() {
			defer group.Done()
			if exclusive(f, identity{}) == nil {
				writes.Add(1)
			}
		}()
	}
	group.Wait()
	if writes.Load() != 1 {
		t.Errorf("writers: %d", writes.Load())
	}
}
func TestDamagedBaselineFailsClosed(t *testing.T) {
	d, _ := initTest(t)
	if e := os.WriteFile(filepath.Join(d, "baseline.json"), []byte("{}"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, err := load(d); err == nil {
		t.Fatal("corrupt baseline")
	}
}
func TestOneAddedExistingOneGone(t *testing.T) {
	dir, b := initTest(t)
	c := testProfiles()
	delete(c, "Profile 3")
	c["Profile 88"] = profile{Name: "Duplicate display", Email: "new@department.company.co.kr", ID: "23456"}
	e := catalog{"Default": {Name: "existing"}}
	r := evaluate(c, e, b, nil)
	if len(r.New) != 1 || r.New[0].Label != "new(company)" {
		t.Fatalf("wrong delta")
	}
	key := b.key("Profile 88", c["Profile 88"])
	if exclusive(filepath.Join(dir, "record-"+key.Account+".json"), key) != nil {
		t.Fatal()
	}
	a, err := attempts(dir)
	if err != nil {
		t.Fatal(err)
	}
	dest := catalog{"Default": e["Default"], "Profile 7": {Name: r.New[0].Label, From: "chrome", Folder: "Profile 88"}}
	if r := evaluate(c, dest, b, a); r.Linked != 1 || r.Review != 0 || len(r.New) != 0 {
		t.Error("duplicate")
	}
	if r := evaluate(c, e, b, a); r.Review != 1 || len(r.New) != 0 {
		t.Error("deleted profile reimported")
	}
}
func TestSettingsPageScriptInIsolatedMock(t *testing.T) {
	// Run the exact settings interaction against synthetic nodes only.
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("optional Node.js test")
	}
	for _, v := range []struct {
		form string
		ok   bool
	}{{"one", true}, {"ambiguous", false}, {"wrongURL", false}} {
		script := `const form=` + q(v.form) + `,id='Profile 20',space='test',name='unit(example)';
 let value='before',saved=false;
 const expect=ok=>{if(!ok)throw Error('bad operation')};
 const createTaskSpace=async (s,x)=>{expect(x.profileId===id&&s===space);return {newPage:async()=>({
 goto:async u=>expect(u==='chrome://settings/manageProfile'),
 url:async()=>form==='wrongURL'?'about:blank':'chrome://settings/manageProfile',
 waitForSelector:async s=>expect(s==='loc=role:textbox'),
 snapshot:async()=>('textbox "Name" [ref=20, loc=css:input]\n text "'+value+'"\n').repeat(form==='ambiguous'?2:1)+'radiogroup',
 fill:async(r,n,opt)=>{expect(r==='@20'&&opt.clearFirst);value=n},
 press:async(r,key)=>{expect(r==='@20'&&key==='Tab');saved=true}
 })}};
 ` + renamePage + `expect(saved&&value==='unit(example)')`
		cmd := exec.Command(node, "--input-type=module")
		cmd.Stdin = strings.NewReader(script)
		out, err := cmd.CombinedOutput()
		if (err == nil) != v.ok || strings.Contains(string(out), "CTE_NAME_OK") != v.ok {
			t.Errorf("case %s failed: %s", v.form, out)
		}
	}
}
