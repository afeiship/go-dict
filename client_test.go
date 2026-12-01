package dict

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const youdaoHello = `{"ec":{"word":[{"usphone":"həˈloʊ","ukphone":"həˈləʊ","ukspeech":"hello&type=1","usspeech":"hello&type=2","trs":[{"tr":[{"l":{"i":["int. 喂，你好"]}}]}]}]}}`

func newTestClient(t *testing.T, youdaoURL, dictAPIURL string) *Client {
	t.Helper()
	c := New(2 * time.Second)
	c.YoudaoBase = youdaoURL
	c.DictAPIBase = dictAPIURL
	return c
}

func youdaoServer(t *testing.T, body string, status int) (*httptest.Server, *string) {
	t.Helper()
	var gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/jsonapi" {
			t.Errorf("youdao path = %s", r.URL.Path)
		}
		gotQuery = r.URL.Query().Get("q")
		w.WriteHeader(status)
		w.Write([]byte(body))
	}))
	return srv, &gotQuery
}

func dictAPIServer(t *testing.T, body string, status int) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/v2/entries/en/") {
			t.Errorf("dictapi path = %s", r.URL.Path)
		}
		w.WriteHeader(status)
		w.Write([]byte(body))
	}))
}

func TestLookupYoudao(t *testing.T) {
	srv, query := youdaoServer(t, youdaoHello, http.StatusOK)
	defer srv.Close()

	e, err := newTestClient(t, srv.URL, "http://127.0.0.1:1").Lookup(context.Background(), "Hello")
	if err != nil {
		t.Fatalf("Lookup: %v", err)
	}
	if e.US != "/həˈloʊ/" || e.UK != "/həˈləʊ/" {
		t.Errorf("phonetics = %q / %q", e.US, e.UK)
	}
	if e.Source != "youdao" || !strings.Contains(e.AudioUS, "type=2") || !strings.Contains(e.AudioUK, "type=1") {
		t.Errorf("source/audio = %q %q %q", e.Source, e.AudioUS, e.AudioUK)
	}
	if len(e.Meanings) != 1 || !strings.Contains(e.Meanings[0], "喂，你好") {
		t.Errorf("meanings = %v", e.Meanings)
	}
	if e.Word != "hello" || *query != "hello" {
		t.Errorf("word = %q, queried = %q, want normalized lowercase", e.Word, *query)
	}
}

func TestLookupYoudaoOnlyUS(t *testing.T) {
	srv, _ := youdaoServer(t, `{"ec":{"word":[{"usphone":"həˈloʊ"}]}}`, http.StatusOK)
	defer srv.Close()

	e, err := newTestClient(t, srv.URL, "http://127.0.0.1:1").Lookup(context.Background(), "hello")
	if err != nil {
		t.Fatalf("Lookup: %v", err)
	}
	if e.US != "/həˈloʊ/" || e.UK != "" {
		t.Errorf("phonetics = %q / %q", e.US, e.UK)
	}
}

func TestLookupFallsBackWhenYoudaoDown(t *testing.T) {
	you, _ := youdaoServer(t, `{}`, http.StatusInternalServerError)
	defer you.Close()
	api := dictAPIServer(t, `[{"word":"hello","phonetics":[{"text":"/həˈləʊ/","audio":"https://x/hello-uk.mp3"},{"text":"/həˈloʊ/","audio":"https://x/hello-us.mp3"}]}]`, http.StatusOK)
	defer api.Close()

	e, err := newTestClient(t, you.URL, api.URL).Lookup(context.Background(), "hello")
	if err != nil {
		t.Fatalf("Lookup: %v", err)
	}
	if e.Source != "dictionaryapi" || e.US != "/həˈloʊ/" || e.UK != "/həˈləʊ/" {
		t.Errorf("entry = %+v", e)
	}
	if !strings.Contains(e.AudioUS, "-us.mp3") || !strings.Contains(e.AudioUK, "-uk.mp3") {
		t.Errorf("audio = %q / %q", e.AudioUS, e.AudioUK)
	}
}

func TestLookupNotFound(t *testing.T) {
	you, _ := youdaoServer(t, `{"ec":{}}`, http.StatusOK)
	defer you.Close()
	api := dictAPIServer(t, `{"title":"No Definitions Found"}`, http.StatusNotFound)
	defer api.Close()

	_, err := newTestClient(t, you.URL, api.URL).Lookup(context.Background(), "asdkjhqwe")
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("want ErrNotFound, got %v", err)
	}
}

func TestLookupDictAPIWithoutAccentHints(t *testing.T) {
	you, _ := youdaoServer(t, `{}`, http.StatusInternalServerError)
	defer you.Close()
	api := dictAPIServer(t, `[{"word":"hello","phonetics":[{"text":"həˈloʊ","audio":""}]}]`, http.StatusOK)
	defer api.Close()

	e, err := newTestClient(t, you.URL, api.URL).Lookup(context.Background(), "hello")
	if err != nil {
		t.Fatalf("Lookup: %v", err)
	}
	if e.US != "/həˈloʊ/" {
		t.Errorf("US = %q, want default-assigned unlabelled phonetic", e.US)
	}
}

func TestLookupInvalidWord(t *testing.T) {
	c := New(time.Second)
	for _, w := range []string{"", "   ", "hello world", "a\tb"} {
		if _, err := c.Lookup(context.Background(), w); !errors.Is(err, ErrInvalidWord) {
			t.Errorf("%q: want ErrInvalidWord, got %v", w, err)
		}
	}
}
