package livetool

// news_nofeed_test.go - read_news_article without a feed that can serve the row: both kinds of
// row come back as text saying what was recorded and how to cite it, never as an error.

import (
	"context"
	"strings"
	"testing"
)

func feedlessNewsroom(t *testing.T) *Newsroom {
	t.Helper()
	dir := t.TempDir()
	rows := []NewsRecord{
		{Vendor: fakeVendor, ArticleID: "a1", Publisher: "Reuters News", Headline: "Testco names a new auditor", PublishedAt: "2026-09-24T10:22:51Z"},
		{Vendor: vendorEulerpool, ArticleID: "ep-1", Publisher: "Portal", Headline: "Testco auditor change", PublishedAt: "2026-09-24T11:00:00Z", URL: "https://news.example/testco-auditor"},
	}
	if _, err := AppendNews(dir, day("2026-09-24"), rows); err != nil {
		t.Fatal(err)
	}
	return NewNewsroom(nil, "", "RLTY", dir, day("2026-09-25"))
}

func TestABrokerRowWithoutABrokerFeedSaysHowToCiteIt(t *testing.T) {
	out, err := feedlessNewsroom(t).Read(context.Background(), ReadArticleArgs{ArticleID: "a1"})
	if err != nil {
		t.Fatalf("a recorded broker row without a feed is an error: %v", err)
	}
	for _, want := range []string{"a1 [Reuters News, 2026-09-24 10:22]", "Testco names a new auditor", "no live broker session", "Cite it by id, publisher and date", "the body was not read"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}
}

func TestAnEulerpoolRowWithoutAFeedHandsOverItsAddress(t *testing.T) {
	out, err := feedlessNewsroom(t).Read(context.Background(), ReadArticleArgs{ArticleID: "ep-1"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "https://news.example/testco-auditor") || !strings.Contains(out, ToolFetchURL) {
		t.Errorf("%s", out)
	}
}
