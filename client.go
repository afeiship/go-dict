package dict

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var (
	// ErrInvalidWord 表示入参不是单个英文单词。
	ErrInvalidWord = errors.New("invalid word")
	// ErrNotFound 表示所有数据源都查不到该词。
	ErrNotFound = errors.New("word not found")
)

const (
	// DefaultYoudaoBase 是有道词典 jsonapi 基地址。
	DefaultYoudaoBase = "https://dict.youdao.com"
	// DefaultDictAPIBase 是 dictionaryapi.dev 基地址（兜底源）。
	DefaultDictAPIBase = "https://api.dictionaryapi.dev"

	// YoudaoAudioUS / YoudaoAudioUK 是有道发音音频地址（type=2 美式、type=1 英式）。
	YoudaoAudioUS = "https://dict.youdao.com/dictvoice?audio=%s&type=2"
	YoudaoAudioUK = "https://dict.youdao.com/dictvoice?audio=%s&type=1"

	// DefaultTimeout 是单源请求超时。
	DefaultTimeout = 10 * time.Second

	maxBodyBytes = 1 << 20
)

// Entry 是一个单词的查询结果。
type Entry struct {
	Word     string   `json:"word"`
	UK       string   `json:"uk"`
	US       string   `json:"us"`
	AudioUK  string   `json:"audioUk"`
	AudioUS  string   `json:"audioUs"`
	Meanings []string `json:"meanings"`
	Source   string   `json:"source"`
}

// Client 依次尝试有道与 dictionaryapi.dev。两个 Base 可注入，便于测试。
type Client struct {
	YoudaoBase  string
	DictAPIBase string
	Timeout     time.Duration
	HTTP        *http.Client
}

// New 构造客户端，timeout <= 0 时取默认值。
func New(timeout time.Duration) *Client {
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	return &Client{
		YoudaoBase:  DefaultYoudaoBase,
		DictAPIBase: DefaultDictAPIBase,
		Timeout:     timeout,
		HTTP:        &http.Client{Timeout: timeout},
	}
}

// Lookup 查询单词音标：主用有道，失败或字段缺失时退回 dictionaryapi.dev。
func (c *Client) Lookup(ctx context.Context, word string) (*Entry, error) {
	w := strings.ToLower(strings.TrimSpace(word))
	if w == "" || strings.ContainsAny(w, " \t\r\n") {
		return nil, ErrInvalidWord
	}

	e, err := c.lookupYoudao(ctx, w)
	if err == nil {
		return e, nil
	}
	e, err2 := c.lookupDictAPI(ctx, w)
	if err2 == nil {
		return e, nil
	}
	if errors.Is(err, ErrNotFound) || errors.Is(err2, ErrNotFound) {
		return nil, ErrNotFound
	}
	return nil, fmt.Errorf("查询失败：有道 %v；dictionaryapi %v", err, err2)
}

type youdaoResp struct {
	Ec struct {
		Word []struct {
			USPhone string `json:"usphone"`
			UKPhone string `json:"ukphone"`
			Trs     []struct {
				Tr []struct {
					L struct {
						I []string `json:"i"`
					} `json:"l"`
				} `json:"tr"`
			} `json:"trs"`
		} `json:"word"`
	} `json:"ec"`
}

func (c *Client) lookupYoudao(ctx context.Context, word string) (*Entry, error) {
	u := strings.TrimRight(c.YoudaoBase, "/") + "/jsonapi?q=" + url.QueryEscape(word)
	var resp youdaoResp
	if err := c.getJSON(ctx, u, &resp); err != nil {
		return nil, err
	}
	if len(resp.Ec.Word) == 0 {
		return nil, ErrNotFound
	}
	w := resp.Ec.Word[0]

	us := wrapPhonetic(w.USPhone)
	uk := wrapPhonetic(w.UKPhone)
	if us == "" && uk == "" {
		return nil, ErrNotFound
	}

	e := &Entry{
		Word:    word,
		UK:      uk,
		US:      us,
		Source:  "youdao",
		AudioUS: fmt.Sprintf(YoudaoAudioUS, url.QueryEscape(word)),
		AudioUK: fmt.Sprintf(YoudaoAudioUK, url.QueryEscape(word)),
	}
	for _, trs := range w.Trs {
		for _, tr := range trs.Tr {
			for _, line := range tr.L.I {
				if line = strings.TrimSpace(line); line != "" {
					e.Meanings = append(e.Meanings, line)
				}
			}
		}
		if len(e.Meanings) >= 3 {
			break
		}
	}
	if len(e.Meanings) > 3 {
		e.Meanings = e.Meanings[:3]
	}
	return e, nil
}

type dictAPIEntry struct {
	Word      string `json:"word"`
	Phonetic  string `json:"phonetic"`
	Phonetics []struct {
		Text  string `json:"text"`
		Audio string `json:"audio"`
	} `json:"phonetics"`
}

func (c *Client) lookupDictAPI(ctx context.Context, word string) (*Entry, error) {
	u := strings.TrimRight(c.DictAPIBase, "/") + "/api/v2/entries/en/" + url.PathEscape(word)
	var entries []dictAPIEntry
	if err := c.getJSON(ctx, u, &entries); err != nil {
		return nil, err
	}
	if len(entries) == 0 {
		return nil, ErrNotFound
	}

	e := &Entry{Word: word, Source: "dictionaryapi"}
	if len(entries) > 0 && entries[0].Word != "" {
		e.Word = entries[0].Word
	}
	for _, p := range entries[0].Phonetics {
		text := wrapPhonetic(p.Text)
		if text == "" {
			continue
		}
		audio := p.Audio
		switch {
		case strings.Contains(audio, "-uk.") && e.UK == "":
			e.UK, e.AudioUK = text, audio
		case strings.Contains(audio, "-us.") && e.US == "":
			e.US, e.AudioUS = text, audio
		case e.US == "" && e.UK == "":
			e.US, e.AudioUS = text, audio
		}
	}
	if e.UK == "" && e.US == "" {
		if text := wrapPhonetic(entries[0].Phonetic); text != "" {
			e.US = text
		}
	}
	if e.UK == "" && e.US == "" {
		return nil, ErrNotFound
	}
	return e, nil
}

// getJSON 拉取裸 JSON；404 视为 ErrNotFound，其他非 200 视为上游异常。
func (c *Client) getJSON(ctx context.Context, u string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; go-dict)")
	req.Header.Set("Accept", "application/json")

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return ErrNotFound
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("上游返回 HTTP %d", resp.StatusCode)
	}

	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
	if err != nil {
		return err
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("解析上游 JSON 失败: %w", err)
	}
	return nil
}

// wrapPhonetic 统一成 /xxx/ 形式，空值原样返回。
func wrapPhonetic(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	s = strings.Trim(s, "/")
	if s == "" {
		return ""
	}
	return "/" + s + "/"
}
