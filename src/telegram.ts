// Minimal Telegram Bot API client and update dispatcher.
//
// Replaces Telegraf: only the API surface this bot actually uses is
// implemented (long polling, send/edit message, callback answers,
// bot commands, multipart photo/document uploads).

export interface Chat {
  id: number;
  type?: string;
}

export interface Message {
  message_id: number;
  chat: Chat;
  text?: string;
  reply_to_message?: Message;
}

export interface CallbackQuery {
  id: string;
  data?: string;
  message?: Message;
}

export interface Update {
  update_id: number;
  message?: Message;
  edited_message?: Message;
  callback_query?: CallbackQuery;
}

export interface BotCommand {
  command: string;
  description: string;
}

export interface BotInfo {
  id: number;
  username?: string;
}

export interface LinkPreviewOptions {
  is_disabled?: boolean;
}

export interface ReplyParameters {
  message_id: number;
  allow_sending_without_reply?: boolean;
}

export interface InlineKeyboardButton {
  text: string;
  callback_data: string;
}

export interface InlineKeyboardMarkup {
  inline_keyboard: InlineKeyboardButton[][];
}

export interface SendMessageExtra {
  parse_mode?: string;
  link_preview_options?: LinkPreviewOptions;
  disable_notification?: boolean;
  reply_parameters?: ReplyParameters;
  reply_markup?: InlineKeyboardMarkup;
}

export interface EditMessageTextExtra {
  parse_mode?: string;
  link_preview_options?: LinkPreviewOptions;
  reply_markup?: InlineKeyboardMarkup;
}

export interface SendMediaExtra {
  disable_notification?: boolean;
  reply_parameters?: ReplyParameters;
}

export interface ResponseParameters {
  retry_after?: number;
}

export interface UploadFile {
  buffer: Uint8Array;
  filename: string;
  contentType?: string;
}

export function callbackButton(text: string, data: string): InlineKeyboardButton {
  return { text, callback_data: data };
}

export function inlineKeyboard(rows: InlineKeyboardButton[][]): InlineKeyboardMarkup {
  return { inline_keyboard: rows };
}

export class TelegramError extends Error {
  readonly code: number;
  readonly description: string;
  readonly parameters?: ResponseParameters;

  constructor(response: {
    error_code: number;
    description: string;
    parameters?: ResponseParameters;
  }) {
    super(`${response.error_code}: ${response.description}`);
    this.name = "TelegramError";
    this.code = response.error_code;
    this.description = response.description;
    this.parameters = response.parameters;
  }
}

interface ApiResponse<T> {
  ok: boolean;
  result?: T;
  error_code?: number;
  description?: string;
  parameters?: ResponseParameters;
}

export interface Context {
  readonly update: Update;
  readonly chat: Chat | undefined;
  readonly message: Message | undefined;
  readonly callbackQuery: CallbackQuery | undefined;
  match: RegExpMatchArray | undefined;
  readonly telegram: TelegramBot;
  reply(text: string, extra?: SendMessageExtra): Promise<Message>;
  replyWithMarkdown(text: string): Promise<Message>;
  editMessageText(text: string, extra?: EditMessageTextExtra): Promise<Message>;
  answerCbQuery(text?: string): Promise<true>;
}

export type MessageContext = Context & { chat: Chat; message: Message };
export type TextContext = MessageContext & { message: Message & { text: string } };
export type EditedMessageContext = Context & {
  chat: Chat;
  update: Update & { edited_message: Message };
};
export type ActionContext = Context & {
  chat: Chat;
  callbackQuery: CallbackQuery;
  match: RegExpMatchArray;
};

export type MessageHandler = (ctx: MessageContext) => Promise<unknown> | unknown;
export type TextHandler = (ctx: TextContext) => Promise<unknown> | unknown;
export type EditedMessageHandler = (ctx: EditedMessageContext) => Promise<unknown> | unknown;
export type ActionHandler = (ctx: ActionContext) => Promise<unknown> | unknown;
export type ErrorHandler = (ctx: Context, error: unknown) => Promise<void> | void;

interface ActionRegistration {
  pattern: RegExp;
  handler: ActionHandler;
}

type FetchImpl = typeof fetch;

function wait(ms: number, signal: AbortSignal): Promise<void> {
  return new Promise((resolve, reject) => {
    if (signal.aborted) {
      reject(signal.reason);
      return;
    }
    const timer = setTimeout(() => {
      signal.removeEventListener("abort", onAbort);
      resolve();
    }, ms);
    const onAbort = () => {
      clearTimeout(timer);
      reject(signal.reason);
    };
    signal.addEventListener("abort", onAbort, { once: true });
  });
}

export class TelegramBot {
  readonly telegram: TelegramBot = this;

  botInfo: BotInfo | undefined = undefined;

  private readonly token: string;
  private readonly fetchImpl: FetchImpl;
  private readonly apiRoot: string;
  private readonly commands = new Map<string, MessageHandler>();
  private readonly actions: ActionRegistration[] = [];
  private readonly textHandlers: TextHandler[] = [];
  private readonly editedMessageHandlers: EditedMessageHandler[] = [];
  private readonly abortController = new AbortController();
  private offset = 0;
  private errorHandler: ErrorHandler | undefined = undefined;

  constructor(token: string, options?: { fetch?: FetchImpl; apiRoot?: string }) {
    this.token = token;
    this.fetchImpl = options?.fetch ?? fetch;
    this.apiRoot = options?.apiRoot ?? "https://api.telegram.org";
  }

  command(name: string, handler: MessageHandler) {
    this.commands.set(name.toLowerCase(), handler);
    return this;
  }

  help(handler: MessageHandler) {
    return this.command("help", handler);
  }

  start(handler: MessageHandler) {
    return this.command("start", handler);
  }

  action(pattern: RegExp, handler: ActionHandler) {
    this.actions.push({ pattern, handler });
    return this;
  }

  on(type: "text", handler: TextHandler): this;
  on(type: "edited_message", handler: EditedMessageHandler): this;
  on(type: "text" | "edited_message", handler: TextHandler | EditedMessageHandler) {
    if (type === "text") {
      this.textHandlers.push(handler as TextHandler);
    } else {
      this.editedMessageHandlers.push(handler as EditedMessageHandler);
    }
    return this;
  }

  onError(handler: ErrorHandler) {
    this.errorHandler = handler;
    return this;
  }

  private apiUrl(method: string) {
    return `${this.apiRoot}/bot${this.token}/${method}`;
  }

  private async parseResult<T>(method: string, response: Response): Promise<T> {
    const body = (await response.json().catch(() => null)) as ApiResponse<T> | null;
    if (body?.ok) {
      return body.result as T;
    }
    if (body && typeof body.error_code === "number") {
      throw new TelegramError({
        error_code: body.error_code,
        description: body.description ?? "",
        parameters: body.parameters,
      });
    }
    throw new Error(`telegram ${method} failed: ${response.status}`);
  }

  async callApi<T>(
    method: string,
    params: Record<string, unknown> = {},
    signal?: AbortSignal,
  ): Promise<T> {
    const response = await this.fetchImpl(this.apiUrl(method), {
      method: "POST",
      headers: { "content-type": "application/json" },
      body: JSON.stringify(params),
      signal,
    });
    return this.parseResult<T>(method, response);
  }

  private async callMultipart<T>(
    method: string,
    fields: Record<string, string>,
    files: { name: string; file: UploadFile }[],
  ): Promise<T> {
    const form = new FormData();
    for (const [key, value] of Object.entries(fields)) {
      form.append(key, value);
    }
    for (const { name, file } of files) {
      form.append(
        name,
        new Blob([new Uint8Array(file.buffer)], { type: file.contentType }),
        file.filename,
      );
    }

    const controller = new AbortController();
    const timer = setTimeout(() => controller.abort(), 30_000);
    try {
      const response = await this.fetchImpl(this.apiUrl(method), {
        method: "POST",
        body: form,
        signal: controller.signal,
      });
      return await this.parseResult<T>(method, response);
    } finally {
      clearTimeout(timer);
    }
  }

  getMe(): Promise<BotInfo> {
    return this.callApi<BotInfo>("getMe");
  }

  deleteWebhook(): Promise<true> {
    return this.callApi<true>("deleteWebhook", {});
  }

  getUpdates(
    params: { offset?: number; timeout?: number; limit?: number; allowed_updates?: string[] } = {},
    signal?: AbortSignal,
  ): Promise<Update[]> {
    return this.callApi<Update[]>("getUpdates", params, signal);
  }

  setMyCommands(commands: BotCommand[]): Promise<true> {
    return this.callApi<true>("setMyCommands", { commands });
  }

  getMyCommands(): Promise<BotCommand[]> {
    return this.callApi<BotCommand[]>("getMyCommands", {});
  }

  sendMessage(chatId: number, text: string, extra?: SendMessageExtra): Promise<Message> {
    return this.callApi<Message>("sendMessage", { chat_id: chatId, text, ...extra });
  }

  editMessageText(
    chatId: number,
    messageId: number,
    text: string,
    extra?: EditMessageTextExtra,
  ): Promise<Message> {
    return this.callApi<Message>("editMessageText", {
      chat_id: chatId,
      message_id: messageId,
      text,
      ...extra,
    });
  }

  answerCallbackQuery(callbackQueryId: string, text?: string): Promise<true> {
    return this.callApi<true>("answerCallbackQuery", { callback_query_id: callbackQueryId, text });
  }

  sendPhoto(chatId: number, file: UploadFile, extra?: SendMediaExtra): Promise<Message> {
    return this.callMultipart<Message>("sendPhoto", this.mediaFields(chatId, extra), [
      { name: "photo", file },
    ]);
  }

  sendDocument(chatId: number, file: UploadFile, extra?: SendMediaExtra): Promise<Message> {
    return this.callMultipart<Message>("sendDocument", this.mediaFields(chatId, extra), [
      { name: "document", file },
    ]);
  }

  sendMediaGroup(chatId: number, files: UploadFile[], extra?: SendMediaExtra): Promise<Message[]> {
    const media = JSON.stringify(
      files.map((_file, i) => ({ type: "photo", media: `attach://file${i}` })),
    );
    return this.callMultipart<Message[]>(
      "sendMediaGroup",
      { ...this.mediaFields(chatId, extra), media },
      files.map((file, i) => ({ name: `file${i}`, file })),
    );
  }

  private mediaFields(chatId: number, extra?: SendMediaExtra): Record<string, string> {
    const fields: Record<string, string> = { chat_id: String(chatId) };
    if (extra?.disable_notification !== undefined) {
      fields.disable_notification = String(extra.disable_notification);
    }
    if (extra?.reply_parameters !== undefined) {
      fields.reply_parameters = JSON.stringify(extra.reply_parameters);
    }
    return fields;
  }

  private createContext(update: Update): Context {
    const bot = this;
    const chat =
      update.message?.chat ?? update.edited_message?.chat ?? update.callback_query?.message?.chat;
    const requireChat = () => {
      if (!chat) {
        throw new Error("context has no chat");
      }
      return chat;
    };

    const ctx: Context = {
      update,
      chat,
      message: update.message,
      callbackQuery: update.callback_query,
      match: undefined,
      telegram: bot,
      reply: (text, extra) => bot.sendMessage(requireChat().id, text, extra),
      replyWithMarkdown: (text) =>
        bot.sendMessage(requireChat().id, text, { parse_mode: "Markdown" }),
      editMessageText: (text, extra) => {
        const message = update.callback_query?.message;
        if (!message) {
          throw new Error("context has no callback message to edit");
        }
        return bot.editMessageText(message.chat.id, message.message_id, text, extra);
      },
      answerCbQuery: (text) => {
        const id = update.callback_query?.id;
        if (!id) {
          throw new Error("context has no callback query to answer");
        }
        return bot.answerCallbackQuery(id, text);
      },
    };
    return ctx;
  }

  private async dispatch(ctx: Context): Promise<void> {
    const update = ctx.update;

    if (update.callback_query) {
      const data = update.callback_query.data ?? "";
      for (const { pattern, handler } of this.actions) {
        const match = data.match(pattern);
        if (match) {
          ctx.match = match;
          await handler(ctx as ActionContext);
          return;
        }
      }
      return;
    }

    if (update.edited_message) {
      for (const handler of this.editedMessageHandlers) {
        await handler(ctx as EditedMessageContext);
      }
      return;
    }

    if (update.message) {
      const text = update.message.text;
      if (text?.startsWith("/")) {
        const commandMatch = text.match(/^\/([a-zA-Z0-9_]+)(?:@([a-zA-Z0-9_]+))?(?:\s|$)/);
        const username = this.botInfo?.username;
        const usernameOk =
          !commandMatch?.[2] ||
          !username ||
          commandMatch[2].toLowerCase() === username.toLowerCase();
        const handler =
          commandMatch && usernameOk ? this.commands.get(commandMatch[1].toLowerCase()) : undefined;
        if (handler) {
          await handler(ctx as MessageContext);
          return;
        }
      }
      if (text !== undefined) {
        for (const handler of this.textHandlers) {
          await handler(ctx as TextContext);
        }
      }
    }
  }

  async handleUpdate(update: Update): Promise<void> {
    const ctx = this.createContext(update);
    try {
      await this.dispatch(ctx);
    } catch (error) {
      try {
        if (this.errorHandler) {
          await this.errorHandler(ctx, error);
        } else {
          console.error("response handler failed", error);
        }
      } catch (inner) {
        console.error("could not send error notification", inner);
      }
    }
  }

  private async poll(): Promise<void> {
    if (this.abortController.signal.aborted) {
      throw new Error("Polling instances must not be reused!");
    }

    let skipOffsetSync = false;
    try {
      while (!this.abortController.signal.aborted) {
        try {
          const updates = await this.getUpdates(
            {
              offset: this.offset,
              timeout: 50,
              allowed_updates: ["message", "edited_message", "callback_query"],
            },
            this.abortController.signal,
          );
          if (updates.length > 0) {
            this.offset = updates[updates.length - 1].update_id + 1;
          }
          for (const update of updates) {
            await this.handleUpdate(update);
          }
        } catch (e) {
          if ((e as Error).name === "AbortError") {
            break;
          }
          if (e instanceof TelegramError && (e.code === 401 || e.code === 409)) {
            skipOffsetSync = true;
            throw e;
          }
          const retryable = !(e instanceof TelegramError) || e.code === 429 || e.code >= 500;
          if (!retryable) {
            throw e;
          }
          const retryAfter = e instanceof TelegramError ? (e.parameters?.retry_after ?? 5) : 5;
          try {
            await wait(retryAfter * 1000, this.abortController.signal);
          } catch {
            break;
          }
        }
      }
    } finally {
      if (!skipOffsetSync) {
        try {
          await this.getUpdates({ offset: this.offset, limit: 1 });
        } catch {
          // Best effort: offset sync only confirms processed updates.
        }
      }
    }
  }

  async launch(): Promise<void> {
    this.botInfo = await this.getMe();
    await this.deleteWebhook();
    await this.poll();
  }

  stop() {
    this.abortController.abort();
  }
}
