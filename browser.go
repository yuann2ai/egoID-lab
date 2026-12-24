package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type loc struct{ chrome, ego, dir, cli string }
type browser interface {
	Call(string, ...string) (string, error)
}
type localCLI string

func (cli localCLI) Call(stdin string, args ...string) (string, error) {
	cmd := exec.Command(string(cli), args...)
	setup(cmd)
	cmd.Stdin = strings.NewReader(stdin)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if cmd.Run() != nil {
		return "", errors.New("ego 명령이 완료되지 않았습니다. 결과를 직접 확인한 뒤 진행하세요.")
	}
	return out.String(), nil
}
func checkTool(b browser) error {
	guide, err := b.Call("", "skill")
	if err != nil || !strings.Contains(guide, "[ego-browser:skill] end of guide") {
		return errors.New("ego의 초기 설정과 CLI 버전을 확인하세요.")
	}
	help, err := b.Call("", "help", "import")
	for _, flag := range []string{"--profile", "--no-default", "--browser", "list"} {
		if err != nil || !strings.Contains(help, flag) {
			return errors.New("이 버전에서는 프로필을 개별 선택해 가져올 수 없습니다.")
		}
	}
	return nil
}

type importEntry struct {
	Source   string `json:"browser_source"`
	Profiles []struct {
		Dir   string `json:"dir_name"`
		Email string `json:"email"`
	} `json:"profiles"`
}

func sourceList(b browser) (map[string]string, error) {
	raw, err := b.Call("", "import", "list")
	if err != nil {
		return nil, err
	}
	var x struct {
		Success bool          `json:"success"`
		Sources []importEntry `json:"browser_sources"`
	}
	if json.Unmarshal([]byte(strings.TrimSpace(raw)), &x) != nil || !x.Success {
		return nil, errors.New("ego의 가져오기 목록을 확인할 수 없습니다.")
	}
	count := 0
	entries := map[string]string{}
	for _, src := range x.Sources {
		if src.Source != "chrome" {
			continue
		}
		count++
		for _, p := range src.Profiles {
			if _, ok := entries[p.Dir]; ok {
				return nil, errors.New("동일한 Chrome 경로가 여러 번 표시됩니다.")
			}
			entries[p.Dir] = p.Email
		}
	}
	if count != 1 || len(entries) == 0 {
		return nil, errors.New("ego에서 Chrome을 하나의 원본으로 확인할 수 없습니다.")
	}
	return entries, nil
}

type view struct {
	Profiles []struct {
		ID      string `json:"id"`
		Name    string `json:"name"`
		Default bool   `json:"isDefault"`
	} `json:"profiles"`
	Spaces []struct {
		ID      int64  `json:"id"`
		Profile string `json:"profileId"`
		Owner   string `json:"ownership"`
	} `json:"spaces"`
}

func live(b browser) (view, error) {
	var v view
	s, err := b.Call("console.log('CTE_VIEW='+JSON.stringify({profiles:await profiles(),spaces:(await listTaskSpaces()).map(({id,profileId,ownership})=>({id,profileId,ownership}))}))", "nodejs")
	if err != nil {
		return v, err
	}
	for _, line := range strings.Split(s, "\n") {
		if strings.HasPrefix(line, "CTE_VIEW=") && json.Unmarshal([]byte(strings.TrimPrefix(line, "CTE_VIEW=")), &v) == nil && len(v.Profiles) > 0 && v.Spaces != nil {
			return v, nil
		}
	}
	return v, errors.New("현재 프로필과 스페이스 목록을 확인할 수 없습니다.")
}
func (v view) contains(old view) bool {
	for _, a := range old.Profiles {
		found := false
		for _, p := range v.Profiles {
			if p == a {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	for _, a := range old.Spaces {
		found := false
		for _, p := range v.Spaces {
			if p == a {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}
func (v view) has(id string) bool {
	for _, p := range v.Profiles {
		if p.ID == id {
			return true
		}
	}
	return false
}
func checkedSource(dir string, a candidate) bool {
	if !browserFolder.MatchString(a.Dir) || a.ID == "" || a.Label == "" || title(a.Mail) != a.Label {
		return false
	}
	// Never follow profile folder redirections for a write-capable import.
	d := filepath.Join(dir, a.Dir)
	for _, f := range []string{dir, d, filepath.Join(d, "Preferences")} {
		stat, err := os.Lstat(f)
		if err != nil || stat.Mode()&os.ModeSymlink != 0 {
			return false
		}
	}
	raw, err := os.ReadFile(filepath.Join(d, "Preferences"))
	if err != nil {
		return false
	}
	var x struct {
		Accounts []struct {
			Email string `json:"email"`
			ID    string `json:"gaia"`
		} `json:"account_info"`
	}
	if json.Unmarshal(raw, &x) != nil {
		return false
	}
	matched := 0
	for _, acct := range x.Accounts {
		if acct.ID == a.ID && strings.EqualFold(acct.Email, a.Mail) {
			matched++
		}
	}
	return matched == 1
}
func importOne(b browser, a candidate) error {
	if !browserFolder.MatchString(a.Dir) || a.ID == "" || a.Label == "" || title(a.Mail) != a.Label {
		return errors.New("선택한 프로필이 유효하지 않습니다.")
	}
	_, err := b.Call("", "import", "--browser", "chrome", "--profile", a.Dir, "--no-default")
	return err
}
func newDestination(old, current catalog, a candidate) (string, bool) {
	if len(current) != len(old)+1 {
		return "", false
	}
	for id, p := range old {
		q, has := current[id]
		if !has || q.Name != p.Name || q.From != p.From || q.Folder != p.Folder {
			return "", false
		}
	}
	for id, p := range current {
		if _, ok := old[id]; ok {
			continue
		}
		if !browserFolder.MatchString(id) || p.From != "chrome" || p.Folder != a.Dir || p.ID != "" && p.ID != a.ID || p.Email != "" && canonical(p.Email) != canonical(a.Mail) {
			return "", false
		}
		return id, true
	}
	return "", false
}
func awaitDestination(root string, old catalog, a candidate) (string, error) {
	limit := time.Now().Add(25 * time.Second)
	for time.Now().Before(limit) {
		if c, err := readCatalog(root); err == nil {
			if id, ok := newDestination(old, c, a); ok {
				return id, nil
			}
		}
		time.Sleep(450 * time.Millisecond)
	}
	return "", errors.New("새 프로필의 원본을 확인하지 못했습니다. 이름 변경 없이 중단했습니다. 다시 가져오지 마세요.")
}
func q(s string) string { v, _ := json.Marshal(s); return string(v) }
func rename(b browser, id string, a candidate, before view) error {
	if !browserFolder.MatchString(id) || before.has(id) || a.Label == "" || title(a.Mail) != a.Label {
		return errors.New("이름 변경 대상을 확인할 수 없습니다.")
	}
	now, err := live(b)
	if err != nil || !now.contains(before) || !now.has(id) || len(now.Profiles) != len(before.Profiles)+1 {
		return errors.New("기존 프로필이나 스페이스가 변경되어 이름 변경을 멈췄습니다.")
	}
	for _, p := range now.Profiles {
		if p.ID != id && strings.EqualFold(p.Name, a.Label) {
			return errors.New("같은 이름의 프로필이 이미 있습니다.")
		}
	}
	space := "New Chrome profile " + digest(id + a.ID + time.Now().String())[:12]
	// A dedicated, user-initiated settings page. No profile files are written.
	script := "const id=" + q(id) + ",name=" + q(a.Label) + ",space=" + q(space) + ";" + renamePage
	res, err := b.Call(script, "nodejs")
	if err != nil || !strings.Contains(res, "CTE_NAME_OK") {
		return errors.New("가져온 뒤 설정 화면에서 이름을 확인하지 못했습니다. 새 프로필의 이름만 직접 확인하세요.")
	}
	closeScript := "const n=" + q(space) + ";const entry=(await listTaskSpaces()).find(x=>x.name===n);if(entry?.ownership==='agent'){const t=await useTaskSpace(n);await t.finish({keep:[]});console.log('CTE_CLOSED')}"
	res, err = b.Call(closeScript, "nodejs")
	if err != nil || !strings.Contains(res, "CTE_CLOSED") {
		return errors.New("이름을 저장한 후 임시 설정 탭 상태를 확인하지 못했습니다.")
	}
	return nil
}

const renamePage = `
const t=await createTaskSpace(space,{profileId:id});
const p=await t.newPage();
await p.goto('chrome://settings/manageProfile');
if((await p.url())!=='chrome://settings/manageProfile')throw Error('page');
await p.waitForSelector('loc=role:textbox',{timeout:5000});
const snap=await p.snapshot({scope:'full_page'});
const boxes=[...snap.matchAll(/\btextbox [^\n]*?ref=(\d+)[^\n]*/g)];
if(boxes.length!==1)throw Error('field');
const ref='@'+boxes[0][1];
await p.fill(ref,name,{clearFirst:true});
await p.press(ref,'Tab');
const lines=(await p.snapshot({scope:'full_page'})).split('textbox');
if(lines.length!==2||!lines[1].split('radiogroup')[0].includes(name))throw Error('verify');
console.log('CTE_NAME_OK');
`
