package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// Browser files are only read. All writes go to the application's private directory.
type profile struct {
	Name   string `json:"name"`
	Email  string `json:"user_name"`
	ID     string `json:"gaia_id"`
	From   string `json:"ego_import_source_browser"`
	Folder string `json:"ego_import_source_profile_dir"`
	Locked bool   `json:"force_signin_profile_locked"`
	Hidden bool   `json:"is_omitted_from_profile_list"`
}
type catalog map[string]profile
type browserState struct {
	Profile struct {
		Info catalog `json:"info_cache"`
	} `json:"profile"`
}

var browserFolder = regexp.MustCompile(`^(Default|Profile [1-9][0-9]{0,8})$`)
var validMail = regexp.MustCompile(`^[a-z0-9._+%-]+@[a-z0-9-]+(?:\.[a-z0-9-]+)+$`)

func readCatalog(dir string) (catalog, error) {
	path := filepath.Join(dir, "Local State")
	f, err := os.Open(path)
	if err != nil {
		return nil, errors.New("브라우저의 첫 설정을 완료한 뒤 다시 확인하세요.")
	}
	defer f.Close()
	var v browserState
	b, err := io.ReadAll(io.LimitReader(f, 64<<20))
	if err != nil || json.Unmarshal(b, &v) != nil || v.Profile.Info == nil {
		return nil, errors.New("프로필 목록을 읽을 수 없어 작업을 중단했습니다.")
	}
	c := catalog{}
	for k, p := range v.Profile.Info {
		if browserFolder.MatchString(k) {
			c[k] = p
		}
	}
	if len(c) == 0 {
		return nil, errors.New("일반 프로필을 찾지 못했습니다.")
	}
	return c, nil
}
func canonical(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if !validMail.MatchString(s) {
		return ""
	}
	a, b, _ := strings.Cut(s, "@")
	if b == "gmail.com" || b == "googlemail.com" {
		a, _, _ = strings.Cut(a, "+")
		a = strings.ReplaceAll(a, ".", "")
		b = "gmail.com"
	}
	if a == "" {
		return ""
	}
	return a + "@" + b
}
func title(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if canonical(s) == "" || len(s) > 180 {
		return ""
	}
	a, b, _ := strings.Cut(s, "@")
	if b == "gmail.com" || b == "googlemail.com" {
		return a
	}
	pieces := strings.Split(b, ".")
	i := len(pieces) - 2
	if len(pieces[len(pieces)-1]) == 2 && i > 0 {
		switch pieces[i] {
		case "ac", "co", "edu", "or", "org", "go", "gov", "com", "net", "ne", "re":
			i--
		}
	}
	return a + "(" + pieces[i] + ")"
}

type identity struct{ Folder, Account, ID string }
type baseline struct {
	Version  int
	Salt     string
	Existing []identity
}

func digest(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }
func (b baseline) key(k string, p profile) identity {
	hash := func(kind, v string) string {
		if v == "" {
			return ""
		}
		return digest(b.Salt + "|" + kind + "|" + v)
	}
	return identity{hash("dir", k), hash("mail", canonical(p.Email)), hash("id", p.ID)}
}
func (b baseline) known(a identity) bool {
	for _, x := range b.Existing {
		if a.Folder == x.Folder || a.Account != "" && a.Account == x.Account || a.ID != "" && a.ID == x.ID {
			return true
		}
	}
	return false
}
func initialize(c catalog, dir string) error {
	if len(c) == 0 {
		return errors.New("기준 목록이 비어 있습니다.")
	}
	salt := make([]byte, 24)
	if _, err := rand.Read(salt); err != nil {
		return err
	}
	b := baseline{Version: 1, Salt: hex.EncodeToString(salt)}
	for k, p := range c {
		b.Existing = append(b.Existing, b.key(k, p))
	}
	return exclusive(filepath.Join(dir, "baseline.json"), b)
}
func exclusive(path string, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, e := f.Write(raw)
	if e == nil {
		e = f.Sync()
	}
	closeErr := f.Close()
	if e != nil {
		return e
	}
	return closeErr
}
func load(dir string) (baseline, error) {
	var b baseline
	raw, e := os.ReadFile(filepath.Join(dir, "baseline.json"))
	bad := errors.New("기준 목록이 없거나 손상됐습니다. 기존 프로필은 그대로 두고 중단합니다.")
	if e != nil || json.Unmarshal(raw, &b) != nil || b.Version != 1 || len(b.Salt) != 48 || len(b.Existing) == 0 {
		return b, bad
	}
	for _, x := range b.Existing {
		if len(x.Folder) != 64 || x.Account != "" && len(x.Account) != 64 || x.ID != "" && len(x.ID) != 64 {
			return b, bad
		}
	}
	return b, nil
}

type candidate struct{ Dir, Mail, Label, ID string }
type report struct {
	Chrome, Ego, Baseline, Known, Linked, Held, Review int
	New                                                []candidate
}

func (r report) String() string {
	return fmt.Sprintf("Chrome %d개   ·   ego %d개\n처음 등록한 프로필 %d개\n새로 가져올 수 있는 프로필 %d개\n확인 보류 %d개   ·   이전 작업 확인 필요 %d개", r.Chrome, r.Ego, r.Baseline, len(r.New), r.Held, r.Review)
}
func evaluate(c, e catalog, b baseline, attempts map[string]bool) report {
	r := report{Chrome: len(c), Ego: len(e), Baseline: len(b.Existing)}
	accounts := map[string]int{}
	labels := map[string]int{}
	ids := map[string]int{}
	for _, p := range c {
		accounts[canonical(p.Email)]++
		labels[title(p.Email)]++
		ids[p.ID]++
	}
	for folder, p := range c {
		k := b.key(folder, p)
		if b.known(k) {
			r.Known++
			continue
		}
		name := title(p.Email)
		mail := canonical(p.Email)
		linked, collision := false, false
		for _, dest := range e {
			if (strings.EqualFold(dest.From, "chrome") && strings.EqualFold(dest.Folder, folder)) || (dest.ID != "" && dest.ID == p.ID) || (mail != "" && canonical(dest.Email) == mail) {
				linked = true
			}
			if name != "" && (strings.EqualFold(strings.TrimSpace(dest.Name), name) || strings.HasSuffix(strings.ToLower(dest.Name), " ("+name+")")) {
				collision = true
			}
		}
		if linked {
			r.Linked++
			continue
		}
		if attempts[k.Account] || attempts[k.Folder] || attempts[k.ID] {
			r.Review++
			continue
		}
		if !browserFolder.MatchString(folder) || collision || p.Hidden || p.Locked || name == "" || p.ID == "" || len(name) > 60 || accounts[mail] != 1 || labels[name] != 1 || ids[p.ID] != 1 {
			r.Held++
			continue
		}
		r.New = append(r.New, candidate{folder, p.Email, name, p.ID})
	}
	sort.Slice(r.New, func(i, j int) bool { return r.New[i].Dir < r.New[j].Dir })
	return r
}
