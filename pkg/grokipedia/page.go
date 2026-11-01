package grokipedia

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type citation struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	URL         string `json:"url"`
}

type image struct {
	ID          string `json:"id,omitempty"`
	URL         string `json:"url"`
	Caption     string `json:"caption"`
	Description string `json:"description,omitempty"`
	Position    int    `json:"position,omitempty"`
	Width       int    `json:"width,omitempty"`
	Height      int    `json:"height,omitempty"`
}

type metadata struct {
	// UpdatedAt and Views are filled from the current API for callers that
	// still read the old field names.
	CreatedAt string `json:"createdAt,omitempty"`
	UpdatedAt string `json:"updatedAt,omitempty"`
	Views     int    `json:"views,omitempty"`

	LastModified   int64    `json:"lastModified,omitempty"`
	ContentLength  int      `json:"contentLength,omitempty"`
	Version        string   `json:"version,omitempty"`
	Categories     []string `json:"categories,omitempty"`
	LastEditor     string   `json:"lastEditor,omitempty"`
	Language       string   `json:"language,omitempty"`
	IsRedirect     bool     `json:"isRedirect,omitempty"`
	RedirectTarget string   `json:"redirectTarget,omitempty"`
}

type stats struct {
	TotalViews    string  `json:"totalViews,omitempty"`
	RecentViews   string  `json:"recentViews,omitempty"`
	DailyAvgViews float64 `json:"dailyAvgViews,omitempty"`
	QualityScore  float64 `json:"qualityScore,omitempty"`
	LastViewed    string  `json:"lastViewed,omitempty"`
}

type Page struct {
	Title       string     `json:"title"`
	Content     string     `json:"content,omitempty"`
	Description string     `json:"description,omitempty"`
	Citations   []citation `json:"citations"`
	Images      []image    `json:"images"`
	Metadata    metadata   `json:"metadata"`
	Stats       stats      `json:"stats,omitempty"`
	Slug        string     `json:"slug"`
}

var ErrNotFound = errors.New("page not found")

type pageOptions struct {
	includeContent bool
}

var defaultPageOptions = pageOptions{
	includeContent: true,
}

type PageOption func(*pageOptions)

func WithoutContent() PageOption {
	return func(opts *pageOptions) {
		opts.includeContent = false
	}
}

func GetPage(ctx context.Context, slug string, opts ...PageOption) (*Page, error) {
	// Default options
	options := defaultPageOptions

	// Apply options
	for _, opt := range opts {
		opt(&options)
	}

	// /api/page was removed. Full articles are served by /api/page-preview;
	// content=0 returns metadata, citations, and images without the body.
	query := url.Values{}
	query.Set("slug", slug)
	if options.includeContent {
		query.Set("content", "1")
	} else {
		query.Set("content", "0")
	}
	pageURL := "https://grokipedia.com/api/page-preview?" + query.Encode()

	timeoutCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(timeoutCtx, http.MethodGet, pageURL, nil)
	if err != nil {
		return nil, fmt.Errorf("error creating request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "grokipedia-mcp")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("error fetching page from Grokipedia API: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		if snippet := truncate(msg, 200); snippet != "" {
			return nil, fmt.Errorf("API error: HTTP %d: %s", resp.StatusCode, snippet)
		}
		return nil, fmt.Errorf("API error: HTTP %d", resp.StatusCode)
	}

	var res struct {
		Page  Page `json:"page"`
		Found bool `json:"found"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		return nil, fmt.Errorf("error parsing API response: %w", err)
	}
	if !res.Found {
		return nil, ErrNotFound
	}

	if res.Page.Citations == nil {
		res.Page.Citations = []citation{}
	}
	if res.Page.Images == nil {
		res.Page.Images = []image{}
	}
	if res.Page.Metadata.UpdatedAt == "" && res.Page.Metadata.LastModified > 0 {
		res.Page.Metadata.UpdatedAt = time.Unix(res.Page.Metadata.LastModified, 0).UTC().Format(time.RFC3339)
	}
	if res.Page.Metadata.Views == 0 && res.Page.Stats.TotalViews != "" {
		if n, err := strconv.Atoi(res.Page.Stats.TotalViews); err == nil {
			res.Page.Metadata.Views = n
		}
	}

	return &res.Page, nil
}

func truncate(b []byte, n int) string {
	s := strings.TrimSpace(string(b))
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}
