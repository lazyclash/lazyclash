package profile

import (
	"github.com/nelvko/lazyclash/internal/testutil"

	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestResolveNameUsesProviderPrecedenceAndURLFallbacks(t *testing.T) {
	for _, tc := range []struct {
		name, explicit, address, title, disposition, want, source string
	}{
		{name: "explicit", explicit: "  用户\t名称  ", title: "服务端", disposition: `attachment; filename="ignored.yaml"`, address: "https://example.com/path.yml", want: "用户 名称", source: NameCustom},
		{name: "plain title", title: "机场 A · 香港 & 东京", disposition: `attachment; filename="ignored.yaml"`, want: "机场 A · 香港 & 东京", source: NameProvider},
		{name: "base64 title", title: "base64:" + base64.StdEncoding.EncodeToString([]byte("机场 B 🚀")), want: "机场 B 🚀", source: NameProvider},
		{name: "unpadded title", title: "base64:" + base64.RawStdEncoding.EncodeToString([]byte("机场 B 🚀")), want: "机场 B 🚀", source: NameProvider},
		{name: "invalid UTF8 title to filename", title: "\xff", disposition: `attachment; filename="Airport UTF8.yaml"`, want: "Airport UTF8.yaml", source: NameProvider},
		{name: "invalid decoded UTF8 title to filename", title: "base64:/w==", disposition: `attachment; filename="Airport Base64.yaml"`, want: "Airport Base64.yaml", source: NameProvider},
		{name: "extended filename first", disposition: `attachment; filename="ignored.yaml"; filename*=UTF-8'zh'%E6%9C%BA%E5%9C%BA%20C.yaml`, want: "机场 C.yaml", source: NameProvider},
		{name: "quoted extended filename", disposition: `attachment; filename*="UTF-8''%E6%9C%BA%E5%9C%BA%20C.yaml"`, want: "机场 C.yaml", source: NameProvider},
		{name: "quoted legacy filename", disposition: `attachment; filename="Airport D; special\"name.yaml"`, want: `Airport D; special"name.yaml`, source: NameProvider},
		{name: "unquoted unicode legacy", disposition: `attachment; filename=机场 D 配置.yaml`, want: "机场 D 配置.yaml", source: NameProvider},
		{name: "invalid title to filename", title: "base64:!invalid", disposition: `attachment; filename="Airport E.yaml"`, want: "Airport E.yaml", source: NameProvider},
		{name: "empty title to filename", title: " \t ", disposition: `attachment; filename="Airport F.yml"`, want: "Airport F.yml", source: NameProvider},
		{name: "invalid extended to legacy", disposition: `attachment; filename*=UTF-8''bad%ZZ; filename="Airport G.yaml"`, want: "Airport G.yaml", source: NameProvider},
		{name: "invalid extended encoding to legacy", disposition: `attachment; filename*=unknown''name; filename="Airport H.yaml"`, want: "Airport H.yaml", source: NameProvider},
		{name: "utf8 invalid extended to legacy", disposition: `attachment; filename*=UTF-8''%FF; filename="Airport I.yaml"`, want: "Airport I.yaml", source: NameProvider},
		{name: "extended Latin1", disposition: `attachment; filename*=ISO-8859-1''caf%E9.yaml`, want: "café.yaml", source: NameProvider},
		{name: "provider filename path is label only", disposition: `attachment; filename="../../private/机场.yaml"`, want: "机场.yaml", source: NameProvider},
		{name: "Windows filename path is label only", disposition: `attachment; filename="..\\..\\private\\机场.yaml"`, want: "机场.yaml", source: NameProvider},
		{name: "URL filename to source", disposition: `attachment; filename="https://user:pass@example.invalid/sub.yaml?token=example#fragment"`, address: "https://example.com/fallback.yml", want: "fallback", source: NameURL},
		{name: "extended URL filename to legacy", disposition: `attachment; filename*=UTF-8''https%3A%2F%2Fexample.invalid%2Fsub.yaml%3Ftoken%3Dexample; filename="香港.yaml"`, want: "香港.yaml", source: NameProvider},
		{name: "wrapped URL filename", disposition: `attachment; filename="订阅（https://example.invalid/sub.yaml?token=example）"`, want: FallbackName, source: NameFallback},
		{name: "network path with query", disposition: `attachment; filename=" //example.invalid/feed?tag=demo "`, address: "https://example.invalid/fallback.yml", want: "fallback", source: NameURL},
		{name: "network authority with credentials", disposition: `attachment; filename="//user:demo@example.invalid"`, address: "https://example.invalid/fallback.yml", want: "fallback", source: NameURL},
		{name: "wrapped network credentials", disposition: `attachment; filename="订阅（//user:demo@example.invalid/feed.yaml）"`, want: FallbackName, source: NameFallback},
		{name: "wrapped network query", disposition: `attachment; filename="订阅（//example.invalid/feed?tag=demo）"`, want: FallbackName, source: NameFallback},
		{name: "wrapped network fragment", disposition: `attachment; filename="See <//example.invalid/feed#demo>"`, want: FallbackName, source: NameFallback},
		{name: "bracket before network query", disposition: `attachment; filename="[Feed]//example.invalid/feed?tag=demo"`, address: "https://example.invalid/daily.yaml", want: "daily", source: NameURL},
		{name: "Chinese bracket before network query", disposition: `attachment; filename="【订阅】//example.invalid/feed?tag=demo"`, address: "https://example.invalid/daily.yaml", want: "daily", source: NameURL},
		{name: "extended bracket before network fragment", disposition: `attachment; filename*=UTF-8''%5BFeed%5D%2F%2Fexample.invalid%2Ffeed%23demo; filename="HK.yaml"`, want: "HK.yaml", source: NameProvider},
		{name: "pipe before network query", disposition: `attachment; filename="source|//example.invalid/feed?tag=sample"`, address: "https://example.invalid/fallback.yml", want: "fallback", source: NameURL},
		{name: "fullwidth pipe before network fragment", disposition: `attachment; filename*=UTF-8''source%EF%BD%9C%2F%2Fexample.invalid%2Ffeed%23sample; filename="HK.yaml"`, want: "HK.yaml", source: NameProvider},
		{name: "wrapped network authority after divider", disposition: `attachment; filename="（来源│//demo@example.invalid）"`, want: FallbackName, source: NameFallback},
		{name: "extended authority to legacy", disposition: `attachment; filename*=UTF-8''%2F%2Fuser%3Ademo%40example.invalid; filename="Local.yaml"`, want: "Local.yaml", source: NameProvider},
		{name: "normalize before extracting label", disposition: `attachment; filename*=UTF-8''https%3A%E2%80%8B%2F%2Fexample.invalid%2Ffeed%3Ftag%3Ddemo`, want: FallbackName, source: NameFallback},
		{name: "at in network basename", disposition: `attachment; filename="//example.invalid/office@home.yaml"`, want: "office@home.yaml", source: NameProvider},
		{name: "pipe in literal filename", disposition: `attachment; filename="HK|JP#1?.yaml"`, want: "HK|JP#1?.yaml", source: NameProvider},
		{name: "repeated local separator", disposition: `attachment; filename="private//office#1.yaml"`, want: "office#1.yaml", source: NameProvider},
		{name: "extended network path with fragment", disposition: `attachment; filename*=UTF-8''%2F%2Fexample.invalid%2Ffeed%23part; filename="HK.yaml"`, want: "HK.yaml", source: NameProvider},
		{name: "network path without query or fragment", disposition: `attachment; filename="//example.invalid/office.yaml"`, want: "office.yaml", source: NameProvider},
		{name: "Windows share with literal number sign", disposition: `attachment; filename="\\\\host\\share\\office#1.yaml"`, want: "office#1.yaml", source: NameProvider},
		{name: "literal filename punctuation", disposition: `attachment; filename="机场 100%#1?.yaml"`, want: "机场 100%#1?.yaml", source: NameProvider},
		{name: "provider title controls cleaned", title: "\x1b[31m  机场\u202e\t A \x1b[0m", want: "机场 A", source: NameProvider},
		{name: "URL unicode path", address: "https://user:password@example.com/%E6%9C%BA%E5%9C%BA%20A.YAML?token=never-in-name#secret", want: "机场 A", source: NameURL},
		{name: "URL trailing slashes", address: "https://example.com/subscription///?token=never-in-name#secret", want: "subscription", source: NameURL},
		{name: "URL encoded slash belongs to last segment", address: "https://example.com/first/second%2Fname.yml", want: "second/name", source: NameURL},
		{name: "URL literal plus", address: "https://example.com/A+B.yaml", want: "A+B", source: NameURL},
		{name: "URL Host", address: "https://user:password@example.com:443/?token=never-in-name#secret", want: "example.com", source: NameURL},
		{name: "URL empty decoded segment", address: "https://example.com/%20%09/?token=never-in-name", want: "example.com", source: NameURL},
		{name: "invalid headers to URL", title: "base64:!", disposition: `attachment; filename*="UTF-8''bad%ZZ"`, address: "https://example.com/fallback.yml", want: "fallback", source: NameURL},
		{name: "empty headers to Host", title: " ", disposition: `attachment; filename=" "`, address: "https://example.com", want: "example.com", source: NameURL},
		{name: "fixed fallback", address: "", want: FallbackName, source: NameFallback},
	} {
		t.Run(tc.name, func(t *testing.T) {
			headers := http.Header{"profile-title": []string{tc.title}, "Content-Disposition": []string{tc.disposition}}
			got := ResolveName(tc.explicit, headers, tc.address)
			if got.Name != tc.want || got.Source != tc.source {
				t.Fatalf("ResolveName = %#v, want %q (%s)", got, tc.want, tc.source)
			}
		})
	}
}

func TestProviderNameWithoutValidHeaderDoesNotResetToURL(t *testing.T) {
	for _, headers := range []http.Header{nil, {"Profile-Title": {"base64:invalid!"}}, {"Content-Disposition": {`attachment; filename*=UTF-8''bad%ZZ`}}, {"Profile-Title": {"\x00\u202e"}}} {
		if got := ProviderName(headers); got != "" {
			t.Fatalf("optional invalid header became a name: %q", got)
		}
	}
}

func TestResolveNameUsesLiteralLocalBasename(t *testing.T) {
	for _, tc := range []struct{ filename, want string }{
		{filename: "配置#1?.yaml", want: "配置#1?"},
		{filename: "100%.yaml", want: "100%"},
		{filename: "literal%20.yaml", want: "literal%20"},
		{filename: "中文 文件.YML", want: "中文 文件"},
		{filename: "Cafe\u0301#%?.yaml", want: "Café#%?"},
	} {
		t.Run(tc.filename, func(t *testing.T) {
			address := filepath.Join(t.TempDir(), "parent#with?delimiters%", tc.filename)
			got := ResolveName("", nil, address)
			if got.Name != tc.want || got.Source != NameURL {
				t.Fatalf("local name = %#v, want %q (%s)", got, tc.want, NameURL)
			}
		})
	}
	address := filepath.Join(t.TempDir(), "配置#1?.yaml")
	headers := http.Header{"Profile-Title": {"Provider name"}}
	for _, tc := range []struct{ explicit, want, source string }{
		{explicit: "", want: "Provider name", source: NameProvider},
		{explicit: "Custom name", want: "Custom name", source: NameCustom},
	} {
		got := ResolveName(tc.explicit, headers, address)
		if got.Name != tc.want || got.Source != tc.source {
			t.Fatalf("local naming precedence = %#v, want %q (%s)", got, tc.want, tc.source)
		}
	}
}

func TestNamesCleanControlsNormalizeUnicodeAndStayBounded(t *testing.T) {
	if got := CleanName("\x1b[31m  Cafe\u0301 \t  机场\u202e \x1b[0m"); got != "Café 机场" {
		t.Fatalf("unsafe or noncanonical name: %q", got)
	}
	name := CleanName(strings.Repeat("机场", 200))
	if !utf8.ValidString(name) || utf8.RuneCountInString(name) != MaxNameRunes {
		t.Fatal("name was not limited at Unicode character boundaries")
	}
	if nameKey("  Café 机场  ") != nameKey("CAFE\u0301\t机场") || nameKey("STRASSE") != nameKey("Straße") {
		t.Fatal("name equality omitted casefold, whitespace or NFC")
	}
}

func TestUniqueNameKeepsIdentityAndAvoidsAccumulatingSuffixes(t *testing.T) {
	profiles := map[string]Record{
		"stable-first": {Name: "机场 A", NameSource: NameProvider, NameBase: "机场 A"},
	}
	second := uniqueName("机场 A", profiles, "")
	if second != "机场 A (1)" {
		t.Fatal("first duplicate was not disambiguated", second)
	}
	profiles["stable-second"] = Record{Name: second, NameSource: NameProvider, NameBase: "机场 A"}
	if third := uniqueName("机场 A", profiles, ""); third != "机场 A (2)" {
		t.Fatal("later duplicate was not disambiguated", third)
	}
	lib := Library{Profiles: profiles}
	for range 3 {
		entry := profiles["stable-second"]
		lib.SetName("stable-second", NameCandidate{Name: entry.NameBase, Source: NameProvider})
		if got := profiles["stable-second"]; got.Name != "机场 A (1)" || got.NameBase != "机场 A" || got.NameSource != NameProvider {
			t.Fatal("update changed the base or accumulated duplicate suffixes", got)
		}
	}
	if got := uniqueName("DEFAULT", profiles, ""); got != "DEFAULT" {
		t.Fatal("the first saved profile may use the display name DEFAULT", got)
	}
	profiles["stable-first"] = Record{Name: "Café Name", NameSource: NameCustom, NameBase: "Café Name"}
	if got := uniqueName("CAFE\u0301\tNAME", profiles, ""); got != "CAFÉ NAME (1)" {
		t.Fatal("visually ambiguous normalized duplicate was accepted", got)
	}
	base := strings.Repeat("长", MaxNameRunes)
	profiles["stable-first"] = Record{Name: base, NameSource: NameCustom, NameBase: base}
	if got := uniqueName(base, profiles, ""); utf8.RuneCountInString(got) != MaxNameRunes || !strings.HasSuffix(got, " (1)") {
		t.Fatal("suffix exceeded the name length limit", got)
	}
}

func TestProfileMetadataRoundTripKeepsIDsSourceAndCAS(t *testing.T) {
	r := Repository{Root: filepath.Join(t.TempDir(), "configuration")}
	source := []byte("rules: ['MATCH,DIRECT']\n")
	revision := Hash(source)
	lib := Library{Version: LibraryVersion,
		Profiles: map[string]Record{
			primaryID: {Spec: Spec{Core: "mihomo", Revision: revision, Source: string(source)}, Name: "机场 A (1)", NameSource: NameProvider, NameBase: "机场 A", Address: "https://example.invalid/feed"},
		},
	}
	testutil.NoError(t, r.Save(lib, nil))
	reopened, expected, err := r.Load()
	baseline := lib.Profiles[primaryID]
	baseline.Spec.Source = ""
	if err != nil || reopened.Version != LibraryVersion || !reflect.DeepEqual(reopened.Profiles[primaryID], baseline) {
		t.Fatal("current metadata did not round-trip", err)
	}
	path := filepath.Join(r.Root, IndexFile)
	onDisk, _ := os.ReadFile(path)
	if !bytes.Equal(onDisk, expected) {
		t.Fatal("loaded CAS bytes differ from the stored index")
	}
	entry := reopened.Profiles[primaryID]
	entry.Name, entry.NameSource, entry.NameBase = "用户名称", NameCustom, "用户名称"
	reopened.Profiles[primaryID] = entry
	testutil.NoError(t, r.Save(reopened, expected))
	published, _, err := r.Load()
	if err != nil || len(published.Profiles) != 1 || published.Profiles[primaryID].Name != "用户名称" || published.Profiles[primaryID].Spec.Revision != revision {
		t.Fatal("display metadata change affected stable IDs or recipe relationships", err)
	}
	if _, err := r.ReadSource(primaryID, revision); err != nil {
		t.Fatal("display metadata change moved managed configuration files", err)
	}
	if err := r.Save(lib, expected); err == nil {
		t.Fatal("metadata save bypassed the compare-and-swap guard")
	}
}

func TestRepositoryRejectsUnsupportedSchemaAndMissingNameMetadata(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(*Library)
	}{
		{"outdated version", func(lib *Library) { lib.Version = LibraryVersion - 1 }},
		{"future version", func(lib *Library) { lib.Version = LibraryVersion + 1 }},
		{"missing display name", func(lib *Library) {
			entry := lib.Profiles[primaryID]
			entry.Name = ""
			lib.Profiles[primaryID] = entry
		}},
		{"missing name source", func(lib *Library) {
			entry := lib.Profiles[primaryID]
			entry.NameSource = ""
			lib.Profiles[primaryID] = entry
		}},
		{"missing candidate name", func(lib *Library) {
			entry := lib.Profiles[primaryID]
			entry.NameBase = ""
			lib.Profiles[primaryID] = entry
		}},
		{"missing all name metadata", func(lib *Library) {
			entry := lib.Profiles[primaryID]
			entry.Name, entry.NameSource, entry.NameBase = "", "", ""
			lib.Profiles[primaryID] = entry
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, lib, original, _ := publishedRepository(t)
			tc.edit(&lib)
			if err := r.Save(lib, original); err == nil {
				t.Fatal("unsupported schema or incomplete metadata was saved")
			}
			path := filepath.Join(r.Root, IndexFile)
			onDisk, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(onDisk, original) {
				t.Fatal("rejected save changed the committed index", err)
			}
			invalid, err := json.Marshal(lib)
			testutil.NoError(t, err)
			testutil.NoError(t, os.WriteFile(path, invalid, 0600))
			if _, _, err := r.Load(); err == nil {
				t.Fatal("unsupported schema or incomplete metadata was loaded")
			}
			onDisk, err = os.ReadFile(path)
			if err != nil || !bytes.Equal(onDisk, invalid) {
				t.Fatal("rejected load rewrote the index", err)
			}
		})
	}
}

func TestDisplayNameProtectsSourceAddressesAndPaths(t *testing.T) {
	for _, label := range []string{"https://private.example/sub?token=example", "Subscription https://example.org", "/tmp/private/config.yaml", "~/private/config.yaml", ""} {
		if got := DisplayName(label, "p-stable"); got != "p-stable" {
			t.Fatalf("unsafe notification label %q", got)
		}
	}
	if got := DisplayName("  香港 / HK  ", "id"); got != "香港 / HK" {
		t.Fatalf("ordinary display name lost: %q", got)
	}
}

func TestDisplayDescriptionProtectsAddressesBeyondNameLimit(t *testing.T) {
	prefix := strings.Repeat("备注", MaxNameRunes)
	if got := DisplayDescription(prefix); got != prefix {
		t.Fatal("ordinary description was truncated to the name limit")
	}
	for _, suffix := range []string{" https://example.invalid/feed", " /tmp/source.yaml", " ~/source.yaml"} {
		description := prefix + suffix
		if DisplayDescription(description) != "" || CleanDescription(description) != description {
			t.Fatal("address was exposed or removed from editable metadata")
		}
	}
}

func TestDisplayMetadataProtectsPathsAfterPunctuation(t *testing.T) {
	for _, value := range []string{
		"来源：/Users/example/private.yaml",
		"来源|/home/example/config.yaml",
		"备注｜~/config.yaml",
		"（来源│/home/example/config.yaml）",
		"来源·/tmp/config.yaml",
		"Notes•~/config.yaml",
		"来源：|//example.invalid/feed?tag=sample",
		"[本地]~/config.yaml",
		"【本地】/home/example/config.yaml",
		"[Feed]//example.invalid/feed?tag=demo",
		"【订阅】//example.invalid/feed#demo",
		"[HK]/[JP]/config.yaml",
		"【香港】/【东京】~/config.yaml",
		"备注(~/private.yaml)",
		"订阅（/home/example/private.yaml）",
		"备份『~/配置.yaml』",
		"来源“/tmp/private.yaml”",
		"“名称”/a/b",
		"“香港”/“东京”/a/b",
		"“香港”/“a/b”",
		"“香港”/“~/a”",
		"“香港”/“东京",
		"“香港”/“东京」",
		"“香港”/「东京」",
		"“”/“东京”",
		`"HK"/"feed?tag=demo"`,
		"配置，/tmp/private.yaml",
		"文件在哪？~/配置.yaml",
		"来源：/【中文】/配置.yaml",
		`file="/tmp/private.yaml"`,
		"notes='~/private.yaml'",
		"ref:~/private.yaml",
		"地址（https://example.invalid/sub?token=example）",
	} {
		if DisplayName(value, "p-stable") != "p-stable" || DisplayDescription(value) != "" {
			t.Errorf("private metadata exposed for %q", value)
		}
		if CleanName(value) != value || CleanDescription(value) != value {
			t.Errorf("editable metadata changed for %q", value)
		}
	}
	for _, value := range []string{
		"Office / HK", "香港/东京", "西区（中文）", "配置#1?%20",
		"香港/东京｜大阪/名古屋", "Office|HK/JP", "来源|../配置.yaml", "Office (HK)/Tokyo",
		"目录：./配置.yaml", "备注(../sub/file.yaml)", "Office/HK.yaml",
		"[HK]/[JP]", "【香港】/【东京】", "[本地]../config.yaml", "【本地】./config.yaml",
		"“香港”/“东京”", "「香港」/「东京」 (1)", `"HK1"/"JP2"`,
		"‘伦敦’/‘巴黎’", "『东京』/『大阪』", "'UK'/'FR'",
	} {
		if DisplayName(value, "p-stable") != value || DisplayDescription(value) != value {
			t.Errorf("ordinary metadata changed for %q", value)
		}
	}
}
