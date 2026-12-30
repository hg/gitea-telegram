import { Markup, Telegraf, TelegramError } from "telegraf";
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
// inline HTML such as <details>) to Telegram HTML parse_mode, so
// plain text stays plain text and only actual code becomes <pre>.
// Protected spans (code, generated tags) are stashed as
// numbered placeholders so escaping and markdown passes cannot
// mangle them. Unmatched markdown characters are left literal,
// which is safe in HTML mode.
function markdownToTelegramHtml(raw: string): string {
  const stashBin: string[] = [];
  const stash = (html: string) => {
    stashBin.push(html);
    return `\u0000${stashBin.length - 1}\u0000`;
  };

  let text = raw
    .replace(/```[^\n]*\n([\s\S]*?)```/g, (_m, code: string) =>
      stash(`<pre>${escapeHtml(code.replace(/\n$/, ""))}</pre>`)
    )
    .replace(/`([^`\n]+)`/g, (_m, code: string) =>
      stash(`<code>${escapeHtml(code)}</code>`)
    )
    .replace(
      /<((?:[a-z][a-z0-9+.-]*):\/\/[^>\s]+|[\w.-]+@[\w.-]+\.[a-z]{2,})>/gi,
      "$1"
    )
    .replace(/<details\b[^>]*>/gi, () => stash("<blockquote>"))
    .replace(/<\/details\s*>/gi, () => stash("</blockquote>"))
    .replace(
      /<summary\b[^>]*>([\s\S]*?)<\/summary>/gi,
      (_m, inner: string) =>
        // Summary gets its own line inside the quote, even when
        // the source HTML puts the content right after it.
        `${stash(`<b>${escapeHtml(stripTags(inner))}</b>`)}\n`
    )
    .replace(/<br\s*\/?>/gi, "\n")
    .replace(/<\/?(p|div|li|ul|ol|tr|h[1-6])\b[^>]*>/gi, "\n")
    .replace(/<\/?[a-zA-Z][^>]*>/g, "");

  const out: string[] = [];
  let quoteBuffer: string[] = [];
  let codeBuffer: string[] = [];
  const flushQuote = () => {
    if (quoteBuffer.length) {
      out.push(
        `${stash("<blockquote>")}${quoteBuffer.join("\n")}${stash(
          "</blockquote>"
        )}`
      );
      quoteBuffer = [];
    }
  };
  const flushCode = () => {
    if (codeBuffer.length) {
      out.push(stash(`<pre>${escapeHtml(codeBuffer.join("\n"))}</pre>`));
      codeBuffer = [];
    }
  };

  for (const line of text.split("\n")) {
    const indented = line.match(/^(?: {4}|\t)(.*)$/);
    if (indented) {
      flushQuote();
      codeBuffer.push(indented[1]);
      continue;
    }
    flushCode();

    const quote = line.match(/^>\s?(.*)$/);
    if (quote) {
      quoteBuffer.push(quote[1]);
      continue;
    }
    flushQuote();

    const heading = line.match(/^#{1,6}\s+(.*)$/);
    if (heading) {
      out.push(`${stash("<b>")}${heading[1]}${stash("</b>")}`);
      continue;
    }

    if (/^\s*([-*_])(?:\s*\1){2,}\s*$/.test(line)) {
      out.push("──────────");
      continue;
    }

    const task = line.match(/^\s*[-*+]\s+\[(x|X| )\]\s+(.*)$/);
    if (task) {
      out.push(`${task[1] === " " ? "☐" : "☑"} ${task[2]}`);
      continue;
    }

    const bullet = line.match(/^\s*[-*+]\s+(.*)$/);
    if (bullet) {
      out.push(`• ${bullet[1]}`);
      continue;
    }

    if (/^\s*\|.*\|\s*$/.test(line)) {
      const cells = line
        .trim()
        .replace(/^\||\|$/g, "")
        .split("|")
        .map((cell) => cell.trim());
      if (!cells.every((cell) => /^:?-{1,}:?$/.test(cell))) {
        out.push(cells.join(" · "));
      }
      continue;
    }

    out.push(line);
  }
  flushCode();
  flushQuote();
  text = out.join("\n");

  text = escapeHtml(text).replace(
    /\[([^\]]+)\]\(((?:[^()]+|\([^()]*\))*)\)/g,
    (_m, label: string, url: string) =>
      `<a href="${url.replaceAll('"', "&quot;")}">${label}</a>`
  );

  text = text
    .replace(/\*\*([\s\S]+?)\*\*/g, "<b>$1</b>")
    .replace(/(^|[^\w])__([\s\S]+?)__(?![\w])/gm, "$1<b>$2</b>")
    .replace(/~~([\s\S]+?)~~/g, "<s>$1</s>")
    .replace(/\*([^*\n]+)\*/g, "<i>$1</i>")
    .replace(/(^|[^\w])_([^_]+?)_(?![\w])/gm, "$1<i>$2</i>");

  return text
    .replace(/\u0000(\d+)\u0000/g, (_m, i: string) => stashBin[Number(i)] ?? "")
    .replace(/\n{3,}/g, "\n\n")
    .trim();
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
