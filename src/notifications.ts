import { Markup, Telegraf, TelegramError } from "telegraf";
import {
  FindNotificationsResult,
  getNotifications,
} from "./db/getNotifications";
import { gitea, notificationCheckMs, telegramToken } from "./consts";
import { msgBeginIssue, msgReplyToThisMsg, msgUnsubIssue } from "./messages";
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

function formatHeader(nt: FindNotificationsResult) {
  const repoUrl = gitea + nt.repo_name;
  const issueUrl = gitea + nt.repo_name + "/issues/" + nt.issue_index;
  const authorUrl = gitea + nt.author_name;

  const repo = `[${nt.repo_name}](${repoUrl})`;
  const author = `[${nt.author_name}](${authorUrl})`;
  const type = formatType(nt);
  const issue = `[#${nt.issue_index} «${nt.issue_name}»](${issueUrl})`;

  const line0 = `в ${repo} от ${author}`.trim();
  const line1 = `${type}\n${issue}`.trim();
  const header = `${line0}\n\n${line1}`;

  return { repoUrl, header };
}

function formatMessage(nt: FindNotificationsResult): Message {
  const { repoUrl, header } = formatHeader(nt);

  if (!nt.comment_text) {
    return { text: `🔔 ${header}` };
  }

  const attachments: AttachmentRef[] = [];

  // Extract attachments before stripping markdown characters:
  // the sanitizing replacements below remove the very brackets
  // the attachment syntax is made of. Current Gitea writes
  // relative destinations such as `![image.png](attachments/<uuid>)`
  // and `[file.xlsx](attachments/<uuid>)`, older ones absolute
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

  const comment = nt.comment_text
    .replaceAll(reAttachment, replacer)
    .replaceAll("`", "")
    .replaceAll("\\", "")
    .replaceAll("[", "")
    .replaceAll("]", "")
    .replaceAll("_", "")
    .replaceAll("*", "");

  return {
    text: `💭 ${header}\n\n\`\`\`\n${comment}\n\`\`\`\n_${msgReplyToThisMsg}_`,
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
    parse_mode: "Markdown",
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
