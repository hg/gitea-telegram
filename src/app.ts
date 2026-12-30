import { Context, Markup, Telegraf, Types } from "telegraf";
import {
  msgBeginIssue,
  msgChooseSubscription,
  msgChooseUserToUnsub,
  msgCommentDeleted,
  msgCommentEdited,
  msgCommentNotFound,
  msgCommentRequirementsNotFound,
  msgCommentSaved,
  msgCommentUnexpectedResponse,
  msgDeleteComment,
  msgEmptyComment,
  msgIssueNotFound,
  msgIssueUnsubbed,
  msgLoginOauth,
  msgNoSubscriptions,
  msgNotFound,
  msgNoUsersToUnsub,
  msgRequestFailed,
  msgRequiredInfoNotFound,
  msgSettingToggleFailed,
  msgStopIssue,
  msgStopwatchStarted,
  msgStopwatchStartFailed,
  msgStopwatchStopFailed,
  msgStopwatchStopped,
  msgSubscribed,
  msgTimeOffNotifications,
  msgTimeOffNotificationsDisabled,
  msgTimeOffNotificationsEnabled,
  msgTokenCreationFailed,
  msgUnknownSetting,
  msgUnsubFailed,
  msgUnsubNotFound,
  msgUnsubSuccess,
  msgUserNotFound,
  msgUserSettings,
} from "./messages";
import {
  allowedGiteaUsernames,
  gitea,
  giteaAuth,
  telegramToken,
} from "./consts";
import { randomId, sleep } from "./util";
import { GiteaApi } from "./gitea";
import { saveToken } from "./db/saveToken";
import { getUser } from "./db/getUser";
import { addSubscription } from "./db/addSubscription";
import { pool } from "./db/pool";
import { findIssue } from "./db/findIssue";
import { unsubFromIssue } from "./db/unsubFromIssue";
import { unsubscribeUser } from "./db/unsubUser";
import { getIssueForComment } from "./db/getIssue";
import { findSubscriptions } from "./db/findSubscriptions";
import { startNotifications, stopNotifications } from "./notifications";
import { updateHolidays } from "./time";
import {
  CommentReceiversResult,
  getCommentReceivers,
} from "./db/getCommentReceivers";
import { saveComment } from "./db/saveComment";
import { getEditCommentInfo } from "./db/getEditCommentInfo";
import { findComment } from "./db/findComment";
import { fixTokenOwner } from "./db/fixTokenOwner";
import { startAuthServer } from "./auth/server";
import { ChatSetting } from "./settings";
import { toggleSetting } from "./db/toggleSetting";

const bot = new Telegraf(telegramToken);

bot.use(async (ctx, next) => {
  try {
    await next();
  } catch (orig) {
    console.error("response handler failed", orig);
    try {
      await ctx.reply(msgRequestFailed);
    } catch (inner) {
      console.error("could not send error notification", inner);
    }
  }
});

export async function subscribeUser(authToken: string, chatId: number) {
  const user = await GiteaApi.getUser(authToken);
  if (
    !user ||
    (allowedGiteaUsernames !== null &&
      !allowedGiteaUsernames.includes(user.username?.toLowerCase() ?? ""))
  ) {
    await bot.telegram.sendMessage(chatId, msgUserNotFound);
    return;
  }

  // Subscribing is idempotent: an existing subscription must not
  // abort the flow, otherwise re-subscribing can never repair a
  // stale/revoked token stored in telegram.token (every API call
  // with it fails, but the user is told they are subscribed).
  await addSubscription(user.id, chatId);

  const response = await GiteaApi.createToken({
    tokenName: `telegram-notifications-${randomId(8)}`,
    basicAuth: giteaAuth.basic,
    username: user.username,
  });

  const token = response.sha1;
  if (!token) {
    await bot.telegram.sendMessage(chatId, msgTokenCreationFailed);
    return;
  }

  await fixTokenOwner(user.id, token);
  await saveToken(user.id, token);

  await bot.telegram.sendMessage(chatId, msgSubscribed(user.username), {
    parse_mode: "Markdown",
  });
}

async function getHelp(ctx: Context) {
  const commands = await ctx.telegram.getMyCommands();
  const help = commands.reduce(
    (acc, val) => `${acc}/${val.command} — ${val.description}\n`,
    ""
  );
  return ctx.reply(help);
}

bot.help(getHelp);

bot.start(getHelp);

bot.action(/deleteComment (\d+)/, async (ctx) => {
  await ctx.answerCbQuery();

  const commentId = Number(ctx.match[1]);
  if (!commentId) {
    throw new Error("comment id not set");
  }

  const comment = await findComment(commentId);
  if (!comment) {
    await ctx.reply(msgCommentNotFound);
    return;
  }

  await GiteaApi.deleteComment({
    commentId: comment.comment_id,
    token: comment.token,
    slug: comment.slug,
  });

  await ctx.editMessageText(msgCommentDeleted);
});

bot.action(/stopIssue (\d+) (\d+)/, async (ctx) => {
  await ctx.answerCbQuery();

  const [, userId, issueId] = ctx.match.map(Number);

  const issue = await findIssue(issueId);
  if (!issue) {
    await ctx.reply(msgIssueNotFound);
    return;
  }

  const user = await getUser(userId);
  if (!user?.token) {
    await ctx.reply(msgUserNotFound);
    return;
  }

  try {
    await GiteaApi.stopStopwatch({
      token: user.token,
      owner: issue.owner_name,
      repo: issue.project,
      issueIndex: issue.index,
    });
    await ctx.reply(
      msgStopwatchStopped(issue.name),
      Markup.inlineKeyboard([
        Markup.button.callback(
          msgBeginIssue,
          `startIssue ${userId} ${issueId}`
        ),
      ])
    );
  } catch (e) {
    console.error("could not stop stopwatch", e);
    await ctx.reply(msgStopwatchStopFailed);
  }
});

bot.action(/startIssue (\d+) (\d+)/, async (ctx) => {
  await ctx.answerCbQuery();

  const [, userId, issueId] = ctx.match.map(Number);

  const issue = await findIssue(issueId);
  if (!issue) {
    await ctx.reply(msgIssueNotFound);
    return;
  }

  const user = await getUser(userId);
  if (!user?.token) {
    await ctx.reply(msgUserNotFound);
    return;
  }

  try {
    await GiteaApi.startStopwatch({
      token: user.token,
      owner: issue.owner_name,
      repo: issue.project,
      issueIndex: issue.index,
    });
    await ctx.reply(
      msgStopwatchStarted(issue.name),
      Markup.inlineKeyboard([
        Markup.button.callback(msgStopIssue, `stopIssue ${userId} ${issueId}`),
      ])
    );
  } catch (e) {
    console.error("could not start stopwatch", e);
    await ctx.reply(msgStopwatchStartFailed);
  }
});

bot.action(/unsubIssue (\d+) (\d+)/, async (ctx) => {
  await ctx.answerCbQuery();

  const [, userId, issueId] = ctx.match.map(Number);

  const issue = await findIssue(issueId);
  if (!issue) {
    await ctx.reply(msgIssueNotFound);
    return;
  }

  const replySuccess = () => ctx.reply(msgIssueUnsubbed(issue.name));

  try {
    const user = await getUser(userId);

    if (user?.token) {
      await GiteaApi.unsubIssue({
        issueIndex: issue.index,
        owner: issue.owner_name,
        project: issue.project,
        user: user.name,
        token: user.token,
      });

      await replySuccess();

      return;
    }
  } catch (e) {
    console.error("could not unsub from issue through api", e);
  }

  const ok = await unsubFromIssue(userId, issueId);
  if (ok) {
    await replySuccess();
  } else {
    await ctx.reply(msgUnsubFailed);
  }
});

bot.command("unsubscribe", async (ctx) => {
  const users = await findSubscriptions(ctx.chat.id);

  if (users.length === 0) {
    await ctx.reply(msgNoUsersToUnsub);
    return;
  }

  const buttons = users.map((user) =>
    Markup.button.callback(user.user_name, `unsubUser ${user.user_id}`)
  );

  await ctx.reply(msgChooseUserToUnsub, Markup.inlineKeyboard(buttons));
});

bot.action(/unsubUser (\d+)/, async (ctx) => {
  await ctx.answerCbQuery();

  const userId = Number(ctx.match[1]);
  const chatId = ctx.chat?.id;

  if (!chatId) {
    throw new Error("chat id is empty");
  }

  const ok = await unsubscribeUser(userId, chatId);
  if (ok) {
    await ctx.reply(msgUnsubSuccess);
  } else {
    await ctx.reply(msgUnsubNotFound);
  }
});

bot.command("subscribe", async (ctx) => {
  const msg = msgLoginOauth(ctx.chat.id);

  return await ctx.reply(msg, {
    link_preview_options: { is_disabled: true },
    parse_mode: "Markdown",
  });
});

bot.action(/toggle (\d+) (\w+)/, async (ctx) => {
  await ctx.answerCbQuery();

  const chatId = ctx.chat?.id;
  const userId = Number(ctx.match[1]);
  const setting = ctx.match[2] as ChatSetting;

  if (!chatId || !userId || !setting) {
    throw new Error("invalid setting toggle " + userId + " " + setting);
  }

  switch (setting) {
    case "notify_always": {
      const result = await toggleSetting(chatId, userId, "notify_always");
      if (result === null) {
        await ctx.reply(msgSettingToggleFailed);
      } else if (result) {
        await ctx.reply(msgTimeOffNotificationsEnabled);
      } else {
        await ctx.reply(msgTimeOffNotificationsDisabled);
      }
      break;
    }

    default:
      await ctx.reply(msgUnknownSetting);
      break;
  }
});

async function subscriptionSettings(ctx: Context, userId: number) {
  const user = await getUser(userId);
  if (!user) {
    return ctx.reply(msgUserNotFound);
  }

  return ctx.reply(
    msgUserSettings(user.name),
    Markup.inlineKeyboard([
      Markup.button.callback(
        msgTimeOffNotifications,
        `toggle ${userId} notify_always`
      ),
    ])
  );
}

bot.action(/settings-user (\d+)/, async (ctx) => {
  await ctx.answerCbQuery();

  const userId = Number(ctx.match[1]);
  if (!userId) {
    throw new Error("user id not set");
  }

  await subscriptionSettings(ctx, userId);
});

bot.command("settings", async (ctx) => {
  const subscriptions = await findSubscriptions(ctx.chat.id);

  if (subscriptions.length === 0) {
    await ctx.reply(msgNoSubscriptions);
    return;
  }

  if (subscriptions.length === 1) {
    const [sub] = subscriptions;
    await subscriptionSettings(ctx, sub.user_id);
    return;
  }

  const keys = subscriptions.map((sub) =>
    Markup.button.callback(`@${sub.user_name}`, `settings-user ${sub.user_id}`)
  );
  await ctx.reply(msgChooseSubscription, Markup.inlineKeyboard(keys));
});

bot.on("edited_message", async (ctx) => {
  const editedMsgId = ctx.update.edited_message.message_id;
  if (!editedMsgId) {
    await ctx.reply(msgRequestFailed);
    return;
  }

  const comment = (ctx.update.edited_message as { text?: string }).text?.trim();
  if (!comment) {
    await ctx.reply(msgEmptyComment);
    return;
  }

  const info = await getEditCommentInfo(editedMsgId);
  if (!info) {
    await ctx.reply(msgRequiredInfoNotFound);
    return;
  }

  const response = await GiteaApi.editComment({
    comment,
    slug: info.slug,
    token: info.token,
    commentId: info.comment_id,
  });

  if (!response?.html_url) {
    await ctx.reply(msgRequestFailed);
    return;
  }

  const msg = msgCommentEdited(response.html_url);
  await ctx.reply(msg, {
    link_preview_options: { is_disabled: true },
    parse_mode: "Markdown",
    reply_parameters: {
      message_id: editedMsgId,
      allow_sending_without_reply: true,
    },
  });
});

bot.on("text", async (ctx) => {
  const origMsgId = ctx.message.reply_to_message?.message_id;
  if (!origMsgId) {
    await ctx.reply(msgNotFound);
    return;
  }

  const comment = ctx.message.text.trim();
  if (!comment) {
    await ctx.reply(msgEmptyComment);
    return;
  }

  const issue = await getIssueForComment(origMsgId);
  if (!issue) {
    await ctx.reply(msgCommentRequirementsNotFound);
    return;
  }

  const response = await GiteaApi.postComment({
    comment,
    slug: issue.slug,
    token: issue.token,
    issueIndex: issue.issue_index,
  });

  if (!response?.html_url) {
    const issueUrl = `${gitea}${issue.slug}/issues/${issue.issue_index}`;
    const msg = msgCommentUnexpectedResponse(issueUrl);
    await ctx.replyWithMarkdown(msg);
    return;
  }

  const extra: Types.ExtraEditMessageText = {
    link_preview_options: { is_disabled: true },
    parse_mode: "Markdown",
    ...Markup.inlineKeyboard([
      Markup.button.callback(msgDeleteComment, `deleteComment ${response.id}`),
    ]),
  };

  const msg = msgCommentSaved(response.html_url, []);
  const reply = await ctx.reply(msg, {
    ...extra,
    reply_parameters: {
      message_id: ctx.message.message_id,
      allow_sending_without_reply: true,
    },
  });

  await saveComment(ctx.message.message_id, origMsgId, response.id);

  async function editMessage(receivers: CommentReceiversResult[]) {
    const msg = msgCommentSaved(
      response.html_url,
      receivers.map((r) => r.user_name)
    );
    await ctx.telegram.editMessageText(
      reply.chat.id,
      reply.message_id,
      undefined,
      msg,
      extra
    );
  }

  // В gitea уведомления о комментариях не создаются в контексте пришедшего запроса.
  // Вместо этого кладётся задача в очередь, которая выполняется с некоторой задержкой
  // в фоновых worker'ах. Поэтому после создания комментария зацицкливаемся, периодически
  // проверяя наличие новых уведомлений по нему. Большая задержка не нужна, если всё
  // настолько плохо, что за пять секунд не создались уведомления, нет смысла дополнительно
  // перегружать базу лишними запросами.
  for (let i = 0; i < 5; ++i) {
    await sleep(1000);
    const receivers = await getCommentReceivers(response.id);
    if (receivers.length) {
      await editMessage(receivers);
      return;
    }
  }

  console.info("could not find notifications for comment", response.id);
});

async function stop() {
  stopNotifications();

  console.info("stopping telegram bot");
  bot.stop();

  console.info("stopping pg pool");
  await pool.end();
}

async function start() {
  startAuthServer();

  await updateHolidays();

  // bot.launch() resolves only after long polling stops, so awaiting
  // it here would prevent the notification loop below from ever
  // starting. Fire and forget, but do fail loudly on launch errors
  // (e.g. an invalid token or a polling conflict).
  bot.launch().catch((e) => {
    console.error("could not launch telegram bot", e);
    process.exit(-1);
  });

  await bot.telegram.setMyCommands([
    { command: "/help", description: "получить справку" },
    { command: "/subscribe", description: "подписаться на уведомления" },
    { command: "/unsubscribe", description: "отписаться от уведомлений" },
    { command: "/settings", description: "изменение настроек подписки" },
  ]);

  startNotifications(bot);

  process.once("SIGINT", stop);
  process.once("SIGTERM", stop);
}

start()
  .then(() => console.info("application started"))
  .catch(() => process.exit(-1));
