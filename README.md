# go-dict

A small Go library for English word phonetics with audio URLs and Chinese meanings, using Youdao with a dictionaryapi.dev fallback.

No API key, no config file. The client tries Youdao first and falls back to dictionaryapi.dev when the primary source fails or lacks phonetics.

## Install

```bash
go get github.com/afeiship/go-dict
```

## Quick start

```go
package main

import (
	"context"
	"fmt"
	"log"

	dict "github.com/afeiship/go-dict"
)

func main() {
	e, err := dict.New(0).Lookup(context.Background(), "hello")
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("%s  %s (US)  %s (UK)\n", e.Word, e.US, e.UK)
	fmt.Println(e.AudioUS)
}
```

`dict.New(0)` uses the default 10s timeout; pass a positive duration to override it.

## Entry

```go
type Entry struct {
	Word     string   // looked-up word
	UK       string   // UK phonetic, e.g. /həˈləʊ/
	US       string   // US phonetic, e.g. /həˈloʊ/
	AudioUK  string   // Youdao or dictionaryapi audio URL
	AudioUS  string   // Youdao or dictionaryapi audio URL
	Meanings []string // up to 3 Chinese meanings (Youdao only)
	Source   string   // "youdao" or "dictionaryapi"
}
```

## Errors

- `dict.ErrInvalidWord` — empty input or input containing whitespace (must be a single word).
- `dict.ErrNotFound` — neither source returned a phonetic for the word.

Both are sentinels and work with `errors.Is`. Other failures are returned as wrapped errors.

## Custom endpoints

Both source bases are exported on `Client`, so tests can point them at a local server:

```go
c := dict.New(5 * time.Second)
c.YoudaoBase = server.URL + "/youdao"
c.DictAPIBase = server.URL + "/dictapi"
```

## Data sources

1. Youdao: `https://dict.youdao.com/jsonapi?q=<word>` — `ec.word[0].usphone` / `ukphone` for phonetics, `trs[].tr[].l.i[]` for meanings.
2. dictionaryapi.dev: `https://api.dictionaryapi.dev/api/v2/entries/en/<word>` — phonetics with `-uk.mp3` / `-us.mp3` audio are mapped to UK / US, unlabeled ones default to US.

## License

MIT
