import { Markup, Telegraf, TelegramError } from "telegraf";
import { marked } from "marked";
import {
  FindNotificationsResult,
  getNotifications,
} from "./db/getNotifications";
import { gitea, notificationCheckMs, telegramToken } from "./consts";
import { msgBeginIssue, msgUnsubIssue } from "./messages";
import { GiteaApi } from "./gitea";
import { saveMessage } from "./db/saveMessage";
import { markNotificationRead } from "./db/markNotification";
import { ExtraReplyMessage } from "telegraf/typings/telegram-types";
import { suppress } from "./util";
import { isTimeOff } from "./time";
import { unsubscribeUserByChat } from "./db/unsubUserByChat";
import { CommentType } from "./db/types";

let stopped = false;

const reAttachment = /(!?)\[([^\]]*)\]\(([^)\s]+)\)/g;
const reAttachmentUuid = /attachments\/([0-9a-fA-F-]{36})/;
const reImageExtension = /\.(png|jpe?g|gif|webp|bmp)$/i;

interface AttachmentRef {
  url: string;
  filename: string;
  image: boolean;
}

interface Message {
  text: string;
  attachments?: AttachmentRef[];
}

function formatType(nt: FindNotificationsResult) {
  switch (nt.comment_type) {
    case CommentType.Comment:
      return "Комментарий";
    case CommentType.Reopen:
      return nt.is_pull ? "PR переоткрыт" : "Задача переоткрыта";
    case CommentType.Close:
      return nt.is_pull ? "Закрыт PR" : "Закрыта задача";
    case CommentType.Assignees:
      return "Назначен ответственный";
    case CommentType.ReviewRequest:
      return "Запрос review";
    case CommentType.DismissReview:
      return "Ваш review отклонён";
    case CommentType.Review:
      return "Опубликован review";
    case CommentType.Code:
      return "Комментарий к коду";
    case CommentType.MergePull:
      return "PR слит";
    default:
      if (nt.issue_closed) {
        return nt.is_pull ? "PR закрыт" : "Задача закрыта";
      }
      return nt.is_pull ? "Новый PR" : "Новая задача";
  }
}

function escapeHtml(text: string): string {
  return text
    .replaceAll("&", "&amp;")
    .replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;");
}

function escapeAttr(text: string): string {
  return escapeHtml(text).replaceAll('"', "&quot;");
}

function stripTags(text: string): string {
  return text.replace(/<\/?[a-zA-Z][^>]*>/g, "");
}

// Convert a Gitea-flavored markdown comment (which may also carry
// inline HTML such as <details>) to Telegram HTML parse_mode using
// marked's GFM lexer (Gitea itself uses goldmark; marked is the
// closest JS equivalent). Plain text stays plain text, only actual
// code becomes <pre>. Raw HTML from the comment is dropped except
// for a small safe mapping, and everything else is escaped, so
// unbalanced user HTML cannot break Telegram entity parsing.
type MdToken = {
  type: string;
  text?: string;
  tokens?: MdToken[];
  items?: MdToken[];
  header?: MdToken[];
  rows?: MdToken[][];
  ordered?: boolean;
  start?: number | string;
  loose?: boolean;
  task?: boolean;
  checked?: boolean;
  lang?: string;
  href?: string;
  [key: string]: unknown;
};

function inlineText(tokens?: MdToken[]): string {
  return (tokens ?? [])
    .map((tok) => {
      if (tok.type === "html") return "";
      if (tok.tokens?.length) return inlineText(tok.tokens);
      return tok.text ?? "";
    })
    .join("");
}

function inlineHtml(html: string): string {
  const lower = html.toLowerCase();
  if (/^<br\b/.test(lower)) return "\n";
  if (/^<details\b/.test(lower)) return "<blockquote>";
  if (/^<\/details/.test(lower)) return "</blockquote>";
  if (/^<summary\b/.test(lower)) return "<b>";
  if (/^<\/summary/.test(lower)) return "</b>\n";
  return "";
}

function renderInline(tokens?: MdToken[]): string {
  return (tokens ?? [])
    .map((tok) => {
      switch (tok.type) {
        case "strong":
          return `<b>${renderInline(tok.tokens)}</b>`;
        case "em":
          return `<i>${renderInline(tok.tokens)}</i>`;
        case "del":
          return `<s>${renderInline(tok.tokens)}</s>`;
        case "codespan":
          return `<code>${escapeHtml(tok.text ?? "")}</code>`;
        case "link":
          return `<a href="${escapeAttr(tok.href ?? "")}">${renderInline(
            tok.tokens
          )}</a>`;
        case "image": {
          const label =
            inlineText(tok.tokens) || tok.href || "";
          return `<a href="${escapeAttr(tok.href ?? "")}">${escapeHtml(
            label
          )}</a>`;
        }
        case "break":
          return "\n";
        case "html":
          return inlineHtml(tok.text ?? "");
        case "text":
          return tok.tokens?.length
            ? renderInline(tok.tokens)
            : escapeHtml(tok.text ?? "");
        default:
          return tok.tokens
            ? renderInline(tok.tokens)
            : escapeHtml(tok.text ?? "");
      }
    })
    .join("");
}

function renderPreTable(rows: string[][]): string | null {
  if (!rows.length) return null;
  const cols = Math.max(...rows.map((r) => r.length));
  const widths: number[] = [];
  for (let i = 0; i < cols; i++) {
    widths.push(Math.max(...rows.map((r) => (r[i] ?? "").length)));
  }
  const total = widths.reduce((a, b) => a + b, 0) + (cols - 1) * 2;
  if (total > 72) return null;
  const lines = rows.map((row) =>
    row.map((cell, i) => cell.padEnd(widths[i])).join("  ").trimEnd()
  );
  return `<pre>${escapeHtml(lines.join("\n"))}</pre>`;
}

function renderTable(tok: MdToken): string {
  const textRows = [
    (tok.header ?? []).map((c) => inlineText(c.tokens)),
    ...(tok.rows ?? []).map((r) => r.map((c) => inlineText(c.tokens))),
  ];
  const pre = renderPreTable(textRows);
  if (pre) return pre;
  const formatted = [
    (tok.header ?? []).map((c) => renderInline(c.tokens)),
    ...(tok.rows ?? []).map((r) => r.map((c) => renderInline(c.tokens))),
  ];
  return formatted.map((r) => r.join(" · ")).join("\n");
}

function renderList(tok: MdToken): string {
  const lines: string[] = [];
  (tok.items ?? []).forEach((item, idx) => {
    const checkbox = (item.tokens ?? []).find(
      (t) => t.type === "checkbox"
    );
    const body = renderBlocks(
      (item.tokens ?? []).filter((t) => t.type !== "checkbox"),
      item.loose ? "\n\n" : "\n"
    );
    let marker: string;
    if (item.task) {
      marker = checkbox?.checked ? "☑ " : "☐ ";
    } else if (tok.ordered) {
      const parsed = parseInt(String(tok.start), 10);
      const start = Number.isNaN(parsed) ? 1 : parsed;
      marker = `${start + idx}. `;
    } else {
      marker = "• ";
    }
    const [first, ...rest] = body.split("\n");
    lines.push(
      marker +
        first +
        (rest.length
          ? "\n" + rest.map((l) => (l ? "  " + l : l)).join("\n")
          : "")
    );
  });
  return lines.join("\n");
}

function renderHtmlBlock(rawHtml: string): string {
  const text = rawHtml.trim();
  if (/<details\b/i.test(text)) {
    const summary = text.match(
      /<summary[^>]*>([\s\S]*?)<\/summary>/i
    )?.[1];
    const inner = text
      .replace(/<details\b[^>]*>/i, "")
      .replace(/<\/details\s*>/i, "")
      .replace(/<summary[^>]*>[\s\S]*?<\/summary>/i, "");
    const head = summary
      ? `<b>${escapeHtml(stripTags(summary))}</b>\n`
      : "";
    return `<blockquote>${head}${markdownToTelegramHtml(
      inner
    )}</blockquote>`;
  }
  if (/<table\b/i.test(text)) {
    const rows: string[][] = [];
    for (const tr of text.matchAll(/<tr[^>]*>([\s\S]*?)<\/tr>/gi)) {
      const cells = [
        ...tr[1].matchAll(/<(?:td|th)[^>]*>([\s\S]*?)<\/(?:td|th)>/gi),
      ].map((c) => stripTags(c[1]).replace(/\s+/g, " ").trim());
      if (cells.length) rows.push(cells);
    }
    if (rows.length) {
      const pre = renderPreTable(rows);
      if (pre) return pre;
      return escapeHtml(
        rows.map((r) => r.join(" · ")).join("\n")
      );
    }
  }
  const cleaned = escapeHtml(
    stripTags(
      text
        .replace(/<br\s*\/?>/gi, "\n")
        .replace(/<\/?(p|div|li|ul|ol|tr|h[1-6])\b[^>]*>/gi, "\n")
    )
  );
  return cleaned.replace(/\n{3,}/g, "\n\n").trim();
}

function renderBlock(tok: MdToken): string {
  switch (tok.type) {
    case "space":
    case "def":
      return "";
    case "paragraph":
      return renderInline(tok.tokens);
    case "heading":
      return `<b>${renderInline(tok.tokens)}</b>`;
    case "code": {
      const lang =
        tok.lang && /^[a-zA-Z0-9_-]+$/.test(tok.lang) ? tok.lang : "";
      const inner = escapeHtml(tok.text ?? "");
      return lang
        ? `<pre><code class="language-${lang}">${inner}</code></pre>`
        : `<pre>${inner}</pre>`;
    }
    case "blockquote":
      return `<blockquote>${renderBlocks(tok.tokens ?? [])}</blockquote>`;
    case "list":
      return renderList(tok);
    case "table":
      return renderTable(tok);
    case "hr":
      return "──────────";
    case "html":
      return renderHtmlBlock(tok.text ?? "");
    default:
      return renderInline([tok]);
  }
}

function renderBlocks(tokens: MdToken[], joiner = "\n\n"): string {
  const parts: string[] = [];
  for (const tok of tokens) {
    const rendered = renderBlock(tok);
    if (rendered) parts.push(rendered);
  }
  return parts.join(joiner);
}

function markdownToTelegramHtml(raw: string): string {
  const tokens = marked.lexer(raw) as unknown as MdToken[];
  return renderBlocks(tokens).replace(/\n{3,}/g, "\n\n").trim();
}

function formatHeader(nt: FindNotificationsResult) {
  const repoUrl = gitea + nt.repo_name;
  const issueUrl = gitea + nt.repo_name + "/issues/" + nt.issue_index;
  const authorUrl = gitea + nt.author_name;

  const repo = `<a href="${escapeAttr(repoUrl)}">${escapeHtml(
    nt.repo_name
  )}</a>`;
  const author = `<a href="${escapeAttr(authorUrl)}">${escapeHtml(
    nt.author_name
  )}</a>`;
  const issue = `<a href="${escapeAttr(issueUrl)}">#${nt.issue_index} «${escapeHtml(
    nt.issue_name
  )}»</a>`;

  const header = `в ${repo} от ${author}\n<b>${escapeHtml(
    formatType(nt)
  )}:</b> ${issue}`;

  return { repoUrl, header };
}

function formatMessage(nt: FindNotificationsResult): Message {
  const { repoUrl, header } = formatHeader(nt);

  if (!nt.comment_text) {
    return { text: `🔔 ${header}` };
  }

  const attachments: AttachmentRef[] = [];

  // Extract attachments before converting the rest of the
  // comment: current Gitea writes relative destinations such as
  // `![image.png](attachments/<uuid>)` and
  // `[file.xlsx](attachments/<uuid>)`, older ones absolute
  // `/attachments/<uuid>` paths.
  const replacer = (
    match: string,
    bang: string,
    label: string,
    destination: string
  ) => {
    const uuid = destination.match(reAttachmentUuid)?.[1];
    if (!uuid) {
      return match;
    }

    const filename = label.trim() || `attachment-${uuid}`;
    const image = bang === "!" || reImageExtension.test(filename);
    attachments.push({
      url: `${repoUrl}/attachments/${uuid}`,
      filename,
      image,
    });

    const kind = image ? "изображение" : "файл";
    return `(${kind} ↓ №${attachments.length})`;
  };

  const comment = markdownToTelegramHtml(
    nt.comment_text.replaceAll(reAttachment, replacer)
  );

  return {
    text: `💭 ${header}\n\n${comment}`,
    attachments,
  };
}

export interface DownloadedAttachment extends AttachmentRef {
  buffer: Buffer;
  contentType?: string;
}

export interface SendImagesRequest {
  chatId: number;
  origMsgId: number;
  attachments: DownloadedAttachment[];
  silent: boolean;
}

interface TelegramFilePart {
  name: string;
  filename: string;
  buffer: Buffer;
  contentType?: string;
}

// Telegraf's multipart upload (sendPhoto/sendMediaGroup/
// sendDocument with a Buffer source) hangs up or stalls against
// the Telegram API with current Node/telegraf versions, so file
// uploads go through fetch/FormData directly.
async function callTelegramUpload(
  method: string,
  fields: Record<string, string>,
  files: TelegramFilePart[]
) {
  const form = new FormData();
  for (const [key, value] of Object.entries(fields)) {
    form.append(key, value);
  }
  for (const file of files) {
    form.append(
      file.name,
      new Blob([new Uint8Array(file.buffer)], {
        type: file.contentType,
      }),
      file.filename
    );
  }

  const controller = new AbortController();
  const timer = setTimeout(() => controller.abort(), 30_000);
  try {
    const response = await fetch(
      `https://api.telegram.org/bot${telegramToken}/${method}`,
      { method: "POST", body: form, signal: controller.signal }
    );
    const body = (await response.json().catch(() => null)) as {
      ok?: boolean;
      description?: string;
    } | null;
    if (!response.ok || !body?.ok) {
      throw new Error(
        `telegram ${method} failed: ${body?.description ?? response.status}`
      );
    }
  } finally {
    clearTimeout(timer);
  }
}

async function sendImages({
  attachments,
  chatId,
  silent,
  origMsgId,
}: SendImagesRequest) {
  const fields: Record<string, string> = {
    chat_id: String(chatId),
    reply_to_message_id: String(origMsgId),
    disable_notification: silent ? "true" : "false",
    allow_sending_without_reply: "true",
  };

  const isPhoto = (a: DownloadedAttachment) => {
    const contentType = a.contentType?.split(";")[0].trim().toLowerCase();
    return (
      a.image ||
      (contentType?.startsWith("image/") &&
        contentType !== "image/svg+xml")
    );
  };

  const photos = attachments.filter(isPhoto);
  const documents = attachments.filter((a) => !isPhoto(a));

  if (photos.length === 1) {
    await callTelegramUpload("sendPhoto", fields, [
      {
        name: "photo",
        filename: photos[0].filename,
        buffer: photos[0].buffer,
        contentType: photos[0].contentType,
      },
    ]);
  }

  if (photos.length > 1) {
    await callTelegramUpload(
      "sendMediaGroup",
      {
        ...fields,
        media: JSON.stringify(
          photos.map((_photo, i) => ({
            type: "photo",
            media: `attach://file${i}`,
          }))
        ),
      },
      photos.map((photo, i) => ({
        name: `file${i}`,
        filename: photo.filename,
        buffer: photo.buffer,
        contentType: photo.contentType,
      }))
    );
  }

  for (const document of documents) {
    await callTelegramUpload("sendDocument", fields, [
      {
        name: "document",
        filename: document.filename,
        buffer: document.buffer,
        contentType: document.contentType,
      },
    ]);
  }
}

function notificationExtra(
  notification: FindNotificationsResult,
  silent: boolean
): ExtraReplyMessage {
  return {
    parse_mode: "HTML",
    disable_web_page_preview: true,
    disable_notification: silent,
    ...Markup.inlineKeyboard([
      Markup.button.callback(
        msgBeginIssue,
        `startIssue ${notification.receiver_id} ${notification.issue_id}`
      ),
      Markup.button.callback(
        msgUnsubIssue,
        `unsubIssue ${notification.receiver_id} ${notification.issue_id}`
      ),
    ]),
  };
}

async function downloadAttachments(
  refs?: AttachmentRef[]
): Promise<DownloadedAttachment[]> {
  if (!refs?.length) {
    return [];
  }
  const promises = refs.map(async (ref) => ({
    ...ref,
    ...(await GiteaApi.downloadAttachment(ref.url)),
  }));
  const results = await Promise.all(promises.map(suppress));
  return results.filter(Boolean) as DownloadedAttachment[];
}

async function sendNotification(
  bot: Telegraf,
  notification: FindNotificationsResult,
  silent: boolean
) {
  const message = formatMessage(notification);
  const attachments = await downloadAttachments(message.attachments);
  const extra = notificationExtra(notification, silent);

  // На большинство пользователей подписан только один чат, поэтому не
  // переусложняем логику переотправки — если удалось доставить оповещение
  // хотя бы в один чат, считаем его доставленным.
  let sent = false;

  for (const chatId of notification.chat_ids) {
    try {
      const tgMsg = await bot.telegram.sendMessage(chatId, message.text, extra);
      sent = true;
      await saveMessage(tgMsg.message_id, chatId, notification.id);
      await sendImages({
        chatId,
        silent,
        origMsgId: tgMsg.message_id,
        attachments,
      });
    } catch (e) {
      console.error("could not send message", chatId, e);

      if (e instanceof TelegramError && e.code === 403) {
        await unsubscribeUserByChat(chatId);
      }
    }
  }

  if (sent) {
    try {
      await markNotificationRead(notification.id);
    } catch (e) {
      console.error("could not mark notification as read", notification, e);
    }
  }
}

async function processNotifications(bot: Telegraf) {
  if (stopped) {
    console.info("application stopped, not processing notifications");
    return;
  }
  try {
    const silent = isTimeOff();
    const notifications = await getNotifications(silent);
    for (const notification of notifications) {
      await sendNotification(bot, notification, silent);
    }
  } catch (e) {
    console.error("could not send notifications", e);
  }
  if (!stopped) {
    startNotifications(bot);
  }
}

export function startNotifications(bot: Telegraf) {
  stopped = false;
  setTimeout(() => processNotifications(bot), notificationCheckMs);
}

export function stopNotifications() {
  stopped = true;
}
