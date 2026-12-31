package githubx

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

type Repo struct {
	Owner string
	Name  string
}

type PullRequest struct {
	Owner    string
	Repo     string
	Number   int
	Title    string
	Body     string
	BaseSHA  string
	HeadSHA  string
	HeadRepo string
	BaseRef  string
	HeadRef  string
	Labels   []string
	Author   string
}

func Token(explicit string) string {
	for _, v := range []string{explicit, os.Getenv("GITHUB_TOKEN"), os.Getenv("INPUT_GITHUB_TOKEN"), os.Getenv("GH_TOKEN")} {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func ReadRepo() *Repo {
	full := os.Getenv("GITHUB_REPOSITORY")
	if full == "" || !strings.Contains(full, "/") {
		return nil
	}
	parts := strings.SplitN(full, "/", 2)
	if parts[0] == "" || parts[1] == "" {
		return nil
	}
	return &Repo{Owner: parts[0], Name: parts[1]}
}

func ReadPullRequest() *PullRequest {
	repo := ReadRepo()
	eventPath := os.Getenv("GITHUB_EVENT_PATH")
	if repo == nil || eventPath == "" {
		return nil
	}
	raw, err := os.ReadFile(eventPath)
	if err != nil {
		return nil
	}
	var payload struct {
		PullRequest *struct {
			Number int    `json:"number"`
			Title  string `json:"title"`
			Body   string `json:"body"`
			User   *struct {
				Login string `json:"login"`
			} `json:"user"`
			Base *struct {
				SHA string `json:"sha"`
				Ref string `json:"ref"`
			} `json:"base"`
			Head *struct {
				Repo struct {
					FullName string `json:"full_name"`
				} `json:"repo"`
				SHA string `json:"sha"`
				Ref string `json:"ref"`
			} `json:"head"`
			Labels []struct {
				Name string `json:"name"`
			} `json:"labels"`
		} `json:"pull_request"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil || payload.PullRequest == nil {
		return nil
	}
	pr := payload.PullRequest
	out := &PullRequest{
		Owner:  repo.Owner,
		Repo:   repo.Name,
		Number: pr.Number,
		Title:  pr.Title,
		Body:   pr.Body,
	}
	if pr.User != nil {
		out.Author = pr.User.Login
	}
	if pr.Base != nil {
		out.BaseSHA = pr.Base.SHA
		out.BaseRef = pr.Base.Ref
	}
	if pr.Head != nil {
		out.HeadSHA = pr.Head.SHA
		out.HeadRepo = pr.Head.Repo.FullName
		out.HeadRef = pr.Head.Ref
	}
	for _, label := range pr.Labels {
		if label.Name != "" {
			out.Labels = append(out.Labels, label.Name)
		}
	}
	return out
}

func Marker(id string) string {
	return "<!-- ci-kit:" + id + " -->"
}

func WrapSticky(id, body string) string {
	return Marker(id) + "\n" + strings.TrimSpace(body) + "\n"
}

const (
	defaultAPIBaseURL      = "https://api.github.com"
	defaultActionsBotLogin = "github-actions[bot]"
	maxCommentBodyChars    = 65536
	commentTruncatedFooter = "\n\n… _(truncated to fit GitHub's 65,536-character comment limit)_"
	maxCommentPages        = 100
	maxRetryAttempts       = 3
	retryBaseDelay         = 200 * time.Millisecond
	retryMaxDelay          = 5 * time.Second
)

func apiBaseURL() string {
	if base := strings.TrimSpace(os.Getenv("GITHUB_API_URL")); base != "" {
		return strings.TrimRight(base, "/")
	}
	return defaultAPIBaseURL
}

func capCommentBody(body string) string {
	if len(body) <= maxCommentBodyChars {
		return body
	}
	limit := maxCommentBodyChars - len(commentTruncatedFooter)
	cut := limit
	for cut > 0 && !utf8.RuneStart(body[cut]) {
		cut--
	}
	prefix := strings.TrimRight(body[:cut], " \t\r\n")
	return prefix + commentTruncatedFooter
}

type retryConfig struct {
	maxAttempts int
	baseDelay   time.Duration
	maxDelay    time.Duration
	sleep       func(time.Duration)
}

func defaultRetryConfig() retryConfig {
	return retryConfig{
		maxAttempts: maxRetryAttempts,
		baseDelay:   retryBaseDelay,
		maxDelay:    retryMaxDelay,
		sleep:       time.Sleep,
	}
}

func isRetryableStatus(code int) bool {
	return code == http.StatusTooManyRequests || (code >= 500 && code <= 599)
}

func parseRetryAfter(val string, now time.Time) (time.Duration, bool) {
	val = strings.TrimSpace(val)
	if val == "" {
		return 0, false
	}
	if secs, err := strconv.Atoi(val); err == nil {
		if secs < 0 {
			return 0, false
		}
		return time.Duration(secs) * time.Second, true
	}
	if t, err := http.ParseTime(val); err == nil {
		d := t.Sub(now)
		if d < 0 {
			return 0, true
		}
		return d, true
	}
	return 0, false
}

func retryDelay(attempt int, retryAfter string, cfg retryConfig) time.Duration {
	if d, ok := parseRetryAfter(retryAfter, time.Now()); ok {
		if d > cfg.maxDelay {
			return cfg.maxDelay
		}
		return d
	}
	delay := cfg.baseDelay
	for i := 1; i < attempt; i++ {
		delay *= 2
		if delay >= cfg.maxDelay {
			return cfg.maxDelay
		}
	}
	if delay > cfg.maxDelay {
		return cfg.maxDelay
	}
	return delay
}

func doWithRetry(client *http.Client, cfg retryConfig, buildReq func() (*http.Request, error)) (*http.Response, []byte, error) {
	if cfg.maxAttempts < 1 {
		cfg.maxAttempts = 1
	}
	if cfg.sleep == nil {
		cfg.sleep = time.Sleep
	}
	var lastErr error
	for attempt := 1; attempt <= cfg.maxAttempts; attempt++ {
		req, err := buildReq()
		if err != nil {
			return nil, nil, err
		}
		resp, err := client.Do(req)
		if err != nil {
			if errors.Is(err, context.Canceled) || attempt == cfg.maxAttempts {
				return nil, nil, err
			}
			lastErr = err
			cfg.sleep(retryDelay(attempt, "", cfg))
			continue
		}
		raw, readErr := io.ReadAll(resp.Body)
		resp.Body.Close()
		if readErr != nil {
			return nil, nil, fmt.Errorf("read GitHub response: %w", readErr)
		}
		if isRetryableStatus(resp.StatusCode) && attempt < cfg.maxAttempts {
			cfg.sleep(retryDelay(attempt, resp.Header.Get("Retry-After"), cfg))
			continue
		}
		return resp, raw, nil
	}
	return nil, nil, lastErr
}

func nextPageURL(linkHeader, currentURL, apiBase string) (string, error) {
	if strings.TrimSpace(linkHeader) == "" {
		return "", nil
	}
	var rawNext string
	for _, part := range strings.Split(linkHeader, ",") {
		segments := strings.Split(strings.TrimSpace(part), ";")
		if len(segments) < 2 {
			continue
		}
		href := strings.TrimSpace(segments[0])
		if !strings.HasPrefix(href, "<") || !strings.HasSuffix(href, ">") {
			continue
		}
		isNext := false
		for _, param := range segments[1:] {
			p := strings.TrimSpace(param)
			if strings.EqualFold(p, `rel="next"`) || strings.EqualFold(p, "rel=next") {
				isNext = true
				break
			}
		}
		if isNext {
			rawNext = strings.TrimSpace(href[1 : len(href)-1])
			break
		}
	}
	if rawNext == "" {
		return "", nil
	}
	base, err := url.Parse(apiBase)
	if err != nil {
		return "", err
	}
	curr, err := url.Parse(currentURL)
	if err != nil {
		return "", err
	}
	next, err := curr.Parse(rawNext)
	if err != nil {
		return "", fmt.Errorf("parse pagination Link header: %w", err)
	}
	if !strings.EqualFold(next.Scheme, base.Scheme) || !strings.EqualFold(next.Host, base.Host) {
		return "", fmt.Errorf("pagination Link header host mismatch")
	}
	return next.String(), nil
}

type commentUser struct {
	Login string `json:"login"`
	Type  string `json:"type"`
}

type comment struct {
	ID   int          `json:"id"`
	Body string       `json:"body"`
	User *commentUser `json:"user"`
}

type commentOwner struct {
	login      string
	requireBot bool
}

func (o commentOwner) matches(u *commentUser) bool {
	if u == nil || o.login == "" || u.Login == "" {
		return false
	}
	if o.requireBot && u.Type != "Bot" {
		return false
	}
	return strings.EqualFold(u.Login, o.login)
}

func hasStickyMarker(body, marker string) bool {
	return strings.HasPrefix(strings.TrimSpace(body), marker)
}

func resolveCommentOwner(client *http.Client, retryCfg retryConfig, apiBase, token string) (commentOwner, error) {
	resp, raw, err := doWithRetry(client, retryCfg, func() (*http.Request, error) {
		req, err := http.NewRequest(http.MethodGet, apiBase+"/user", nil)
		if err != nil {
			return nil, err
		}
		auth(req, token)
		return req, nil
	})
	if err != nil {
		return commentOwner{}, fmt.Errorf("get authenticated user: %s", redactToken(err.Error(), token))
	}
	if resp.StatusCode == http.StatusForbidden {
		return commentOwner{login: defaultActionsBotLogin, requireBot: true}, nil
	}
	if resp.StatusCode == http.StatusNotFound {
		return commentOwner{}, nil
	}
	if resp.StatusCode >= 300 {
		return commentOwner{}, fmt.Errorf("get authenticated user: HTTP %d: %s", resp.StatusCode, redactToken(truncate(string(raw), 300), token))
	}
	var u commentUser
	if err := json.Unmarshal(raw, &u); err != nil {
		return commentOwner{}, err
	}
	login := strings.TrimSpace(u.Login)
	if login == "" {
		return commentOwner{}, nil
	}
	return commentOwner{login: login, requireBot: u.Type == "Bot"}, nil
}

func UpsertStickyComment(token, owner, repo string, issue int, markerID, body string) (string, error) {
	client := &http.Client{Timeout: 20 * time.Second}
	return upsertStickyComment(client, apiBaseURL(), token, owner, repo, issue, markerID, body)
}

func upsertStickyComment(client *http.Client, apiBase, token, owner, repo string, issue int, markerID, body string) (string, error) {
	return upsertStickyCommentWithRetry(client, defaultRetryConfig(), apiBase, token, owner, repo, issue, markerID, body)
}

func upsertStickyCommentWithRetry(client *http.Client, retryCfg retryConfig, apiBase, token, owner, repo string, issue int, markerID, body string) (string, error) {
	apiBase = strings.TrimRight(apiBase, "/")
	marker := Marker(markerID)
	body = capCommentBody(body)
	payload, err := json.Marshal(map[string]string{"body": body})
	if err != nil {
		return "", err
	}
	var (
		ownerResolved bool
		commentAuthor commentOwner
	)
	nextURL := fmt.Sprintf("%s/repos/%s/%s/issues/%d/comments?per_page=100", apiBase, owner, repo, issue)
	for page := 0; nextURL != "" && page < maxCommentPages; page++ {
		pageURL := nextURL
		resp, raw, err := doWithRetry(client, retryCfg, func() (*http.Request, error) {
			req, err := http.NewRequest(http.MethodGet, pageURL, nil)
			if err != nil {
				return nil, err
			}
			auth(req, token)
			return req, nil
		})
		if err != nil {
			return "", fmt.Errorf("list comments: %s", redactToken(err.Error(), token))
		}
		if resp.StatusCode >= 300 {
			return "", fmt.Errorf("list comments: HTTP %d: %s", resp.StatusCode, redactToken(truncate(string(raw), 300), token))
		}
		var comments []comment
		if err := json.Unmarshal(raw, &comments); err != nil {
			return "", err
		}
		for _, c := range comments {
			if c.User != nil && hasStickyMarker(c.Body, marker) {
				if !ownerResolved {
					commentAuthor, err = resolveCommentOwner(client, retryCfg, apiBase, token)
					if err != nil {
						return "", err
					}
					ownerResolved = true
				}
				if commentAuthor.matches(c.User) {
					patchURL := fmt.Sprintf("%s/repos/%s/%s/issues/comments/%d", apiBase, owner, repo, c.ID)
					if err := doJSON(client, retryCfg, http.MethodPatch, patchURL, token, payload); err != nil {
						return "", err
					}
					return "updated", nil
				}
			}
		}
		nextURL, err = nextPageURL(resp.Header.Get("Link"), pageURL, apiBase)
		if err != nil {
			return "", err
		}
	}
	postURL := fmt.Sprintf("%s/repos/%s/%s/issues/%d/comments", apiBase, owner, repo, issue)
	if err := doJSON(client, retryCfg, http.MethodPost, postURL, token, payload); err != nil {
		return "", err
	}
	return "posted", nil
}

func MaybeComment(markerID, body, token string) string {
	token = Token(token)
	if token == "" {
		return "skipped (missing token)"
	}
	pr := ReadPullRequest()
	repo := ReadRepo()
	if pr == nil || repo == nil || pr.Number <= 0 {
		return "skipped (no pull request context)"
	}
	return commentStatus(UpsertStickyComment(token, repo.Owner, repo.Name, pr.Number, markerID, body))
}

func commentStatus(status string, err error) string {
	if err != nil {
		msg := singleLine(err.Error())
		if strings.Contains(msg, "HTTP 401") {
			return "skipped (HTTP 401)"
		}
		if strings.Contains(msg, "HTTP 403") {
			return "skipped (HTTP 403)"
		}
		return "error: " + msg
	}
	return status
}

func Annotate(severity, file string, line int, message string) {
	if os.Getenv("GITHUB_ACTIONS") != "true" {
		return
	}
	fmt.Fprintln(os.Stderr, FormatAnnotation(severity, file, line, message))
}

func WriteOutput(key, value string) {
	if !validOutputKey(key) {
		return
	}
	path := os.Getenv("GITHUB_OUTPUT")
	if path == "" {
		return
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	if strings.ContainsAny(value, "\r\n") {
		delim, err := outputDelimiter(value)
		if err != nil {
			return
		}
		fmt.Fprintf(f, "%s<<%s\n%s\n%s\n", key, delim, value, delim)
		return
	}
	fmt.Fprintf(f, "%s=%s\n", key, value)
}

func validOutputKey(key string) bool {
	if key == "" || strings.Contains(key, "<<") {
		return false
	}
	for _, r := range key {
		if r == '=' || r == '\r' || r == '\n' || r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

func outputDelimiter(value string) (string, error) {
	var buf [16]byte
	for {
		if _, err := rand.Read(buf[:]); err != nil {
			return "", err
		}
		delim := "ci_kit_" + hex.EncodeToString(buf[:])
		if !strings.Contains(value, delim) {
			return delim, nil
		}
	}
}

func FormatAnnotation(severity, file string, line int, message string) string {
	kind := "error"
	if severity == "warning" {
		kind = "warning"
	}
	var b strings.Builder
	b.WriteString("::")
	b.WriteString(kind)
	if file != "" {
		b.WriteString(" file=")
		b.WriteString(escapeProp(file))
		if line > 0 {
			b.WriteString(",line=")
			b.WriteString(fmt.Sprintf("%d", line))
		}
	}
	b.WriteString("::")
	b.WriteString(escapeData(message))
	return b.String()
}

func auth(req *http.Request, token string) {
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "ci-kit")
}

func doJSON(client *http.Client, retryCfg retryConfig, method, url, token string, payload []byte) error {
	resp, raw, err := doWithRetry(client, retryCfg, func() (*http.Request, error) {
		req, err := http.NewRequest(method, url, bytes.NewReader(payload))
		if err != nil {
			return nil, err
		}
		auth(req, token)
		req.Header.Set("Content-Type", "application/json")
		return req, nil
	})
	if err != nil {
		return fmt.Errorf("%s %s: %s", method, url, redactToken(err.Error(), token))
	}
	if resp.StatusCode >= 300 {
		return fmt.Errorf("%s %s: HTTP %d: %s", method, url, resp.StatusCode, redactToken(truncate(string(raw), 300), token))
	}
	return nil
}

func redactToken(s, token string) string {
	if token == "" {
		return s
	}
	return strings.ReplaceAll(s, token, "[REDACTED]")
}

func escapeProp(s string) string {
	s = strings.ReplaceAll(s, "%", "%25")
	s = strings.ReplaceAll(s, "\r", "%0D")
	s = strings.ReplaceAll(s, "\n", "%0A")
	s = strings.ReplaceAll(s, ":", "%3A")
	s = strings.ReplaceAll(s, ",", "%2C")
	return s
}

func escapeData(s string) string {
	s = strings.ReplaceAll(s, "%", "%25")
	s = strings.ReplaceAll(s, "\r", "%0D")
	s = strings.ReplaceAll(s, "\n", "%0A")
	return s
}

func singleLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func truncate(s string, n int) string {
	s = singleLine(s)
	if n <= 0 {
		return ""
	}
	if len(s) <= n {
		return s
	}
	return s[:n]
}
