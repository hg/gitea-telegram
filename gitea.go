package main

// Gitea REST client over net/http. Requests honour the scheme in
// GITEA_URL, and every call has a timeout.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

type OAuthTokenRequest struct {
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
	Code         string `json:"code"`
	GrantType    string `json:"grant_type"`
	RedirectURI  string `json:"redirect_uri"`
}

type OAuthTokenResponse struct {
	AccessToken  string `json:"access_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int    `json:"expires_in"`
	RefreshToken string `json:"refresh_token"`
}

type GiteaCreateTokenResponse struct {
	ID             int64  `json:"id"`
	Name           string `json:"name"`
	SHA1           string `json:"sha1"`
	TokenLastEight string `json:"token_last_eight"`
}

type GiteaUser struct {
	ID        int64  `json:"id"`
	Login     string `json:"login"`
	FullName  string `json:"full_name"`
	Email     string `json:"email"`
	AvatarURL string `json:"avatar_url"`
	Language  string `json:"language"`
	IsAdmin   bool   `json:"is_admin"`
	Username  string `json:"username"`
}

// UsernameOrLogin returns the API username, falling back to login.
func (u *GiteaUser) UsernameOrLogin() string {
	if u.Username != "" {
		return u.Username
	}
	return u.Login
}

type GiteaCommentResponse struct {
	ID               int64     `json:"id"`
	HTMLURL          string    `json:"html_url"`
	PullRequestURL   string    `json:"pull_request_url"`
	IssueURL         string    `json:"issue_url"`
	User             GiteaUser `json:"user"`
	OriginalAuthor   string    `json:"original_author"`
	OriginalAuthorID int64     `json:"original_author_id"`
	Body             string    `json:"body"`
	CreatedAt        string    `json:"created_at"`
	UpdatedAt        string    `json:"updated_at"`
}

type GiteaClient struct {
	base           string // GITEA_URL without trailing slash
	serviceToken   string
	httpClient     *http.Client
	downloadClient *http.Client
}

func NewGiteaClient(giteaURL, serviceToken string) *GiteaClient {
	download := &http.Client{
		Timeout: 120 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	return &GiteaClient{
		base:           strings.TrimRight(giteaURL, "/"),
		serviceToken:   serviceToken,
		httpClient:     &http.Client{Timeout: 30 * time.Second},
		downloadClient: download,
	}
}

// doJSON performs a JSON request. authHeader is the full
// Authorization header value ("token …", "bearer …", "basic …") or
// "" for none. Status >= 400 is an error carrying the body, so a
// revoked-token 401 can never be mistaken for success.
func (c *GiteaClient) doJSON(ctx context.Context, authHeader, method, path string, body any, out any) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, reader)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if authHeader != "" {
		req.Header.Set("Authorization", authHeader)
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode >= 400 {
		return fmt.Errorf("gitea api %s %s failed with %d: %s", method, path, resp.StatusCode, string(raw))
	}
	if out == nil {
		return nil
	}
	contentType := resp.Header.Get("Content-Type")
	if !strings.Contains(contentType, "json") {
		return nil
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("could not parse response: %w", err)
	}
	return nil
}

func (c *GiteaClient) StartStopwatch(ctx context.Context, token, owner, repo string, issueIndex int64) error {
	path := fmt.Sprintf("/api/v1/repos/%s/%s/issues/%d/stopwatch/start", owner, repo, issueIndex)
	return c.doJSON(ctx, "token "+token, http.MethodPost, path, nil, nil)
}

func (c *GiteaClient) StopStopwatch(ctx context.Context, token, owner, repo string, issueIndex int64) error {
	path := fmt.Sprintf("/api/v1/repos/%s/%s/issues/%d/stopwatch/stop", owner, repo, issueIndex)
	return c.doJSON(ctx, "token "+token, http.MethodPost, path, nil, nil)
}

func (c *GiteaClient) UnsubIssue(ctx context.Context, token, owner, project string, issueIndex int64, user string) error {
	path := fmt.Sprintf("/api/v1/repos/%s/%s/issues/%d/subscriptions/%s", owner, project, issueIndex, user)
	return c.doJSON(ctx, "token "+token, http.MethodDelete, path, nil, nil)
}

func (c *GiteaClient) PostComment(ctx context.Context, token, slug string, issueIndex int64, comment string) (*GiteaCommentResponse, error) {
	path := fmt.Sprintf("/api/v1/repos/%s/issues/%d/comments", slug, issueIndex)
	var out GiteaCommentResponse
	if err := c.doJSON(ctx, "token "+token, http.MethodPost, path, map[string]string{"body": comment}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *GiteaClient) DeleteComment(ctx context.Context, token, slug string, commentID int64) error {
	path := fmt.Sprintf("/api/v1/repos/%s/issues/comments/%d", slug, commentID)
	return c.doJSON(ctx, "token "+token, http.MethodDelete, path, nil, nil)
}

func (c *GiteaClient) EditComment(ctx context.Context, token, slug string, commentID int64, comment string) (*GiteaCommentResponse, error) {
	path := fmt.Sprintf("/api/v1/repos/%s/issues/comments/%d", slug, commentID)
	var out GiteaCommentResponse
	if err := c.doJSON(ctx, "token "+token, http.MethodPatch, path, map[string]string{"body": comment}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *GiteaClient) CreateToken(ctx context.Context, basicAuth, username, tokenName string) (*GiteaCreateTokenResponse, error) {
	path := fmt.Sprintf("/api/v1/users/%s/tokens", username)
	// Current Gitea/Forgejo rejects token creation without scopes;
	// the token is used to post, edit and delete comments and to
	// toggle issue stopwatches.
	body := map[string]any{"name": tokenName, "scopes": []string{"write:issue"}}
	var out GiteaCreateTokenResponse
	if err := c.doJSON(ctx, "basic "+basicAuth, http.MethodPost, path, body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *GiteaClient) GetUser(ctx context.Context, oauthToken string) (*GiteaUser, error) {
	var out GiteaUser
	if err := c.doJSON(ctx, "bearer "+oauthToken, http.MethodGet, "/api/v1/user", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *GiteaClient) OAuthToken(ctx context.Context, req OAuthTokenRequest) (*OAuthTokenResponse, error) {
	var out OAuthTokenResponse
	if err := c.doJSON(ctx, "", http.MethodPost, "/login/oauth/access_token", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// DownloadAttachment fetches url with the service token. Error and
// redirect responses (status >= 300) are rejected instead of being
// resolved as if they were the file.
func (c *GiteaClient) DownloadAttachment(ctx context.Context, url string) ([]byte, string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("Authorization", "token "+c.serviceToken)
	resp, err := c.downloadClient.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, resp.Body)
		return nil, "", fmt.Errorf("download %s failed with %d", url, resp.StatusCode)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, "", err
	}
	return body, resp.Header.Get("Content-Type"), nil
}
