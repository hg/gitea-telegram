import { Markup, Telegraf, TelegramError } from "telegraf";
import {
  FindNotificationsResult,
  getNotifications,
} from "./db/getNotifications";
import { gitea, notificationCheckMs } from "./consts";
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

const reAttachment =
  /!\[[^\]]*]\((\/attachments\/\w{8}-(?:\w{4}-){3}\w{12})\)/g;

interface Message {
  text: string;
  images?: string[];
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

  const images: string[] = [];

  const replacer = (_match: string, url: string) => {
    images.push(`${repoUrl}${url}`);
    return `(изображение ↓ №${images.length})`;
  };

  const comment = nt.comment_text
    .replaceAll("`", "")
    .replaceAll("\\", "")
    .replaceAll("[", "")
    .replaceAll("]", "")
    .replaceAll("_", "")
    .replaceAll("*", "")
    .replaceAll(reAttachment, replacer);

  return {
    text: `💭 ${header}\n\n\`\`\`\n${comment}\n\`\`\`\n_${msgReplyToThisMsg}_`,
    images,
  };
}

export interface SendImagesRequest {
  bot: Telegraf;
  chatId: number;
  origMsgId: number;
  buffers: Buffer[];
  silent: boolean;
}

async function sendImages({
  buffers,
  bot,
  chatId,
  silent,
  origMsgId,
}: SendImagesRequest) {
  const extra: ExtraReplyMessage = {
    reply_to_message_id: origMsgId,
    disable_notification: silent,
    allow_sending_without_reply: true,
  };

  if (buffers.length === 1) {
    await bot.telegram.sendPhoto(chatId, { source: buffers[0] }, extra);
  }

  if (buffers.length > 1) {
    await bot.telegram.sendMediaGroup(
      chatId,
      buffers.map((source) => ({
        type: "photo",
        media: { source },
      })),
      extra
    );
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

async function downloadImages(urls?: string[]): Promise<Buffer[]> {
  if (!urls?.length) {
    return [];
  }
  const promises = urls.map(GiteaApi.downloadAttachment).map(suppress);
  const results = await Promise.all(promises);
  return results.filter(Boolean) as Buffer[];
}

async function sendNotification(
  bot: Telegraf,
  notification: FindNotificationsResult,
  silent: boolean
) {
  const message = formatMessage(notification);
  const images = await downloadImages(message.images);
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
        bot,
        chatId,
        silent,
        origMsgId: tgMsg.message_id,
        buffers: images,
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
