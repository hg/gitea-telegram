import { giteaAuth, giteaUrl } from "./consts";
import { Buffer } from "buffer";
import http from "http";
import https, { RequestOptions } from "https";

export interface OAuthTokenRequest {
  client_id: string;
  client_secret: string;
  code: string;
  grant_type: string;
  redirect_uri: string;
}

export interface OAuthTokenResponse {
  readonly access_token: string;
  readonly token_type: string;
  readonly expires_in: number;
  readonly refresh_token: string;
}

export interface GiteaCreateTokenRequest {
  basicAuth: string;
  username: string;
  tokenName: string;
}

export interface GiteaCreateTokenResponse {
  readonly id: number;
  readonly name: string;
  readonly sha1: string;
  readonly token_last_eight: string;
}

export interface GiteaUser {
  id: number;
  login: string;
  full_name: string;
  email: string;
  avatar_url: string;
  language: string;
  is_admin: boolean;
  last_login: string;
  created: string;
  restricted: boolean;
  username: string;
}

export interface GiteaCommentResponse {
  id: number;
  html_url: string;
  pull_request_url: string;
  issue_url: string;
  user: GiteaUser;
  original_author: string;
  original_author_id: number;
  body: string;
  created_at: string;
  updated_at: string;
}

export interface GiteaCommentRequest {
  token: string;
  slug: string;
  issueIndex: number;
  comment: string;
}

export interface GiteaCommentDeleteRequest {
  token: string;
  slug: string;
  commentId: number;
}

export interface GiteaCommentEditRequest extends GiteaCommentDeleteRequest {
  comment: string;
}

export interface GiteaUnsubIssueRequest {
  token: string;
  owner: string;
  project: string;
  issueIndex: number;
  user: string;
}

export interface StartStopwatchRequest {
  token: string;
  owner: string;
  repo: string;
  issueIndex: number;
}

function makeRequest<Request, Response>(
  authToken: string,
  method: string,
  path: string,
  body?: Request
): Promise<Response> {
  if (!path.startsWith("/")) {
    path = "/" + path;
  }

  const headers: Record<string, string> = {
    "Content-Type": "application/json",
  };
  if (authToken) {
    headers["Authorization"] = authToken;
  }

  const options: RequestOptions = {
    method,
    host: giteaUrl.host,
    protocol: giteaUrl.protocol,
    path,
    headers,
  };

  return new Promise((resolve, reject) => {
    const request = https.request(options, (response) => {
      const chunks: Uint8Array[] = [];
      response.on("data", (chunk) => chunks.push(chunk));
      response.on("end", () => {
        const raw = Buffer.concat(chunks).toString("utf8");
        // An HTTP error must not be resolved as if it were a
        // successful response: callers check response fields
        // (e.g. html_url) or assume success outright, which turned
        // failures such as a revoked token (401) into fake
        // "success" replies and skipped fallbacks.
        if (response.statusCode && response.statusCode >= 400) {
          reject(
            new Error(
              `gitea api ${method} ${path} failed with ${response.statusCode}: ${raw}`
            )
          );
          return;
        }
        if (response.headers["content-type"]?.includes("json")) {
          try {
            const model: Response = JSON.parse(raw);
            if (model) {
              resolve(model);
            } else {
              reject(new Error("could not parse response: " + raw));
            }
          } catch (e) {
            console.error("could not parse json", e);
            reject(e);
          }
        } else {
          resolve(raw as unknown as Response);
        }
      });
      response.on("error", (err) => reject(err));
    });

    if (body) {
      const json = JSON.stringify(body);
      request.write(json);
    }

    request.end();
  });
}

export class GiteaApi {
  static startStopwatch({
    token,
    owner,
    repo,
    issueIndex,
  }: StartStopwatchRequest) {
    const path = `/api/v1/repos/${owner}/${repo}/issues/${issueIndex}/stopwatch/start`;
    return makeRequest(`token ${token}`, "POST", path);
  }

  static stopStopwatch({
    token,
    owner,
    repo,
    issueIndex,
  }: StartStopwatchRequest) {
    const path = `/api/v1/repos/${owner}/${repo}/issues/${issueIndex}/stopwatch/stop`;
    return makeRequest(`token ${token}`, "POST", path);
  }

  static unsubIssue({
    issueIndex,
    owner,
    project,
    token,
    user,
  }: GiteaUnsubIssueRequest) {
    const path = `/api/v1/repos/${owner}/${project}/issues/${issueIndex}/subscriptions/${user}`;
    return makeRequest(`token ${token}`, "DELETE", path);
  }

  static postComment({
    comment,
    slug,
    issueIndex,
    token,
  }: GiteaCommentRequest): Promise<GiteaCommentResponse> {
    const path = `/api/v1/repos/${slug}/issues/${issueIndex}/comments`;
    return makeRequest(`token ${token}`, "POST", path, { body: comment });
  }

  static deleteComment({
    token,
    slug,
    commentId,
  }: GiteaCommentDeleteRequest): Promise<GiteaCommentResponse> {
    const path = `/api/v1/repos/${slug}/issues/comments/${commentId}`;
    return makeRequest(`token ${token}`, "DELETE", path);
  }

  static createToken({
    tokenName,
    basicAuth,
    username,
  }: GiteaCreateTokenRequest): Promise<GiteaCreateTokenResponse> {
    const path = `/api/v1/users/${username}/tokens`;
    // Current Gitea/Forgejo rejects token creation without scopes
    // ("access token must have a scope"); the token is used to post,
    // edit and delete comments and to toggle issue stopwatches.
    return makeRequest(`basic ${basicAuth}`, "POST", path, {
      name: tokenName,
      scopes: ["write:issue"],
    });
  }

  static getUser(oauthToken: string): Promise<GiteaUser> {
    const path = `api/v1/user`;
    return makeRequest(`bearer ${oauthToken}`, "GET", path);
  }

  static oauthToken(request: OAuthTokenRequest): Promise<OAuthTokenResponse> {
    const path = "/login/oauth/access_token";
    return makeRequest("", "POST", path, request);
  }

  static editComment({
    comment,
    commentId,
    slug,
    token,
  }: GiteaCommentEditRequest): Promise<GiteaCommentResponse> {
    const path = `/api/v1/repos/${slug}/issues/comments/${commentId}`;
    return makeRequest(`token ${token}`, "PATCH", path, { body: comment });
  }

  static downloadAttachment(url: string): Promise<{
    buffer: Buffer;
    contentType?: string;
  }> {
    const options: RequestOptions = {
      headers: { Authorization: `token ${giteaAuth.token}` },
    };
    const getter = url.startsWith("http://") ? http.get : https.get;
    return new Promise((resolve, reject) => {
      getter(url, options, (response) => {
        // Reject error/redirect responses (e.g. a redirect to the
        // login page when the token is invalid) instead of
        // resolving their HTML body as if it were the file.
        if (response.statusCode && response.statusCode >= 300) {
          response.resume();
          reject(
            new Error(
              `download ${url} failed with ${response.statusCode}`
            )
          );
          return;
        }
        const chunks: Uint8Array[] = [];
        response.on("data", (chunk) => chunks.push(chunk));
        response.on("end", () =>
          resolve({
            buffer: Buffer.concat(chunks),
            contentType: response.headers["content-type"],
          })
        );
        response.on("error", (err) => reject(err));
      }).on("error", reject);
    });
  }
}
