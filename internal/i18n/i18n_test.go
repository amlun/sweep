package i18n

import "testing"

func TestDefaultLanguageIsChinese(t *testing.T) {
	Set(Chinese)
	if got := T("取消"); got != "取消" {
		t.Fatalf("chinese T = %q", got)
	}
}

func TestEnglishTranslation(t *testing.T) {
	Set(English)
	defer Set(Chinese)
	if got := T("取消"); got != "Cancel" {
		t.Fatalf("english T(取消) = %q", got)
	}
	if got := T("日常清理"); got != "Daily cleanup" {
		t.Fatalf("english T(日常清理) = %q", got)
	}
	if got := T("未知未收录字符串"); got != "未知未收录字符串" {
		t.Fatalf("missing key should pass through, got %q", got)
	}
}

func TestPatternTranslation(t *testing.T) {
	Set(English)
	defer Set(Chinese)
	got := T("扫描用时 1.5 秒 · 检查 12 个文件")
	want := "Scan took 1.5 s · checked 12 files"
	if got != want {
		t.Fatalf("pattern = %q, want %q", got, want)
	}
}

func TestDetectEnglish(t *testing.T) {
	if detect([]string{"en_US.UTF-8"}) != English {
		t.Fatal("expected English")
	}
	if detect([]string{"C", "POSIX", "zh_CN.UTF-8"}) != Chinese {
		t.Fatal("expected Chinese")
	}
	if detect([]string{"de_DE.UTF-8"}) != Chinese {
		t.Fatal("non-English should fall back to Chinese")
	}
}

func TestSyncFromLocale(t *testing.T) {
	SyncFromLocale("en-US")
	if Current() != English {
		t.Fatal("en-US should select English")
	}
	SyncFromLocale("zh-Hans")
	if Current() != Chinese {
		t.Fatal("zh-Hans should select Chinese")
	}
	SyncFromLocale("fr")
	if Current() != Chinese {
		t.Fatal("fr should keep Chinese")
	}
}
