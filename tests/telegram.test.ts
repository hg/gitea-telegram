import assert from "node:assert/strict";
import { describe, test } from "node:test";
import {
  TelegramBot,
  TelegramError,
  callbackButton,
  inlineKeyboard,
  type Update,
} from "../src/telegram.ts";

interface FakeOk {
  ok: true;
  result: unknown;
}

interface FakeErr {
  ok: false;
  error_code: number;
  description: string;
  parameters?: { retry_after?: number };
}

type FakeBody = FakeOk | FakeErr;

interface Call {
  url: string;
  method: string;
  params: Record<string, unknown> | null;
  form: FormData | null;
}

function makeFetch(responder: (call: Call) => FakeBody) {
  const calls: Call[] = [];
  const fetchImpl = (async (url: string, init: RequestInit = {}) => {
    const call: Call = {
      url: String(url),
      method: String(url).split("/").pop() ?? "",
      params: typeof init.body === "string" ? JSON.parse(init.body) : null,
      form: init.body instanceof FormData ? init.body : null,
    };
    calls.push(call);
    const body = responder(call);
    return {
      ok: true,
      status: 200,
      json: async () => body,
    } as unknown as Response;
  }) as unknown as typeof fetch;
  return { calls, fetchImpl };
}

function makeBot(responder: (call: Call) => FakeBody) {
  const fake = makeFetch(responder);
  return { bot: new TelegramBot("TESTTOKEN", { fetch: fake.fetchImpl }), calls: fake.calls };
}

const chat = { id: 100000000, type: "private" };

function textUpdate(text: string, updateId = 1): Update {
  return { update_id: updateId, message: { message_id: 10, chat, text } };
}

describe("callApi", () => {
  test("posts JSON to the method URL and returns result", async () => {
    const { bot, calls } = makeBot(() => ({ ok: true, result: { id: 1, username: "mybot" } }));

    const me = await bot.getMe();

    assert.deepEqual(me, { id: 1, username: "mybot" });
    assert.equal(calls.length, 1);
    assert.equal(calls[0].url, "https://api.telegram.org/botTESTTOKEN/getMe");
    assert.deepEqual(calls[0].params, {});
  });

  test("throws TelegramError with code and description on ok:false", async () => {
    const { bot } = makeBot(() => ({
      ok: false,
      error_code: 403,
      description: "Forbidden: bot was blocked by the user",
    }));

    await assert.rejects(bot.sendMessage(1, "hi"), (e: unknown) => {
      assert.ok(e instanceof TelegramError);
      assert.equal(e.code, 403);
      assert.equal(e.description, "Forbidden: bot was blocked by the user");
      return true;
    });
  });

  test("sendMessage/editMessageText/answerCallbackQuery map parameters", async () => {
    const { bot, calls } = makeBot(() => ({ ok: true, result: { message_id: 5, chat } }));

    await bot.sendMessage(100000000, "hello", {
      parse_mode: "HTML",
      link_preview_options: { is_disabled: true },
      disable_notification: true,
      reply_parameters: { message_id: 50, allow_sending_without_reply: true },
      reply_markup: inlineKeyboard([[callbackButton("Go", "go 1")]]),
    });
    assert.deepEqual(calls[0].params, {
      chat_id: 100000000,
      text: "hello",
      parse_mode: "HTML",
      link_preview_options: { is_disabled: true },
      disable_notification: true,
      reply_parameters: { message_id: 50, allow_sending_without_reply: true },
      reply_markup: { inline_keyboard: [[{ text: "Go", callback_data: "go 1" }]] },
    });

    await bot.editMessageText(100000000, 50, "edited", { parse_mode: "Markdown" });
    assert.deepEqual(calls[1].params, {
      chat_id: 100000000,
      message_id: 50,
      text: "edited",
      parse_mode: "Markdown",
    });

    await bot.answerCallbackQuery("cb1");
    assert.equal(calls[2].method, "answerCallbackQuery");
    assert.equal(calls[2].params?.callback_query_id, "cb1");
  });

  test("setMyCommands/getMyCommands round-trip", async () => {
    const commands = [{ command: "/help", description: "help" }];
    const { bot, calls } = makeBot((call) =>
      call.method === "getMyCommands" ? { ok: true, result: commands } : { ok: true, result: true },
    );

    await bot.setMyCommands(commands);
    assert.deepEqual(calls[0].params, { commands });
    assert.deepEqual(await bot.getMyCommands(), commands);
  });
});

describe("inlineKeyboard helpers", () => {
  test("build expected markup shapes", () => {
    assert.deepEqual(callbackButton("Yes", "y"), { text: "Yes", callback_data: "y" });
    assert.deepEqual(
      inlineKeyboard([
        [callbackButton("A", "a"), callbackButton("B", "b")],
        [callbackButton("C", "c")],
      ]),
      {
        inline_keyboard: [
          [
            { text: "A", callback_data: "a" },
            { text: "B", callback_data: "b" },
          ],
          [{ text: "C", callback_data: "c" }],
        ],
      },
    );
  });
});

describe("dispatch", () => {
  test("command handler matches, reply goes to message chat", async () => {
    const { bot, calls } = makeBot(() => ({ ok: true, result: { message_id: 11, chat } }));
    let seenChatId: number | undefined;
    bot.command("subscribe", async (ctx) => {
      seenChatId = ctx.chat.id;
      await ctx.reply("link");
    });

    await bot.handleUpdate(textUpdate("/subscribe"));

    assert.equal(seenChatId, 100000000);
    assert.equal(calls[0].method, "sendMessage");
    assert.deepEqual(calls[0].params, { chat_id: 100000000, text: "link" });
  });

  test("command with @otherbot falls through to text handler, @mybot matches", async () => {
    const { bot } = makeBot(() => ({ ok: true, result: { message_id: 11, chat } }));
    bot.botInfo = { id: 1, username: "mybot" };
    const seen: string[] = [];
    bot.command("subscribe", async () => {
      seen.push("command");
    });
    bot.on("text", async (ctx) => {
      seen.push(`text:${ctx.message.text}`);
    });

    await bot.handleUpdate(textUpdate("/subscribe@otherbot"));
    await bot.handleUpdate(textUpdate("/subscribe@mybot"));
    await bot.handleUpdate(textUpdate("/unknowncmd"));
    await bot.handleUpdate(textUpdate("plain text"));

    assert.deepEqual(seen, [
      "text:/subscribe@otherbot",
      "command",
      "text:/unknowncmd",
      "text:plain text",
    ]);
  });

  test("edited_message goes to edited handlers only", async () => {
    const { bot } = makeBot(() => ({ ok: true, result: { message_id: 11, chat } }));
    const seen: string[] = [];
    bot.on("text", async () => {
      seen.push("text");
    });
    bot.on("edited_message", async (ctx) => {
      seen.push(`edited:${ctx.update.edited_message.message_id}:${ctx.update.edited_message.text}`);
    });

    await bot.handleUpdate({
      update_id: 7,
      edited_message: { message_id: 42, chat, text: "new text" },
    });

    assert.deepEqual(seen, ["edited:42:new text"]);
  });

  test("action handler gets match groups; answerCbQuery and editMessageText target callback message", async () => {
    const { bot, calls } = makeBot(() => ({ ok: true, result: { message_id: 50, chat } }));
    let seenMatch: string[] | undefined;
    bot.action(/toggle (\d+) (\w+)/, async (ctx) => {
      seenMatch = [...ctx.match];
      await ctx.answerCbQuery();
      await ctx.editMessageText("done");
    });

    await bot.handleUpdate({
      update_id: 8,
      callback_query: {
        id: "cb9",
        data: "toggle 249 notify_always",
        message: { message_id: 50, chat },
      },
    });

    assert.deepEqual(seenMatch, ["toggle 249 notify_always", "249", "notify_always"]);
    assert.equal(calls[0].method, "answerCallbackQuery");
    assert.equal(calls[0].params?.callback_query_id, "cb9");
    assert.equal(calls[1].method, "editMessageText");
    assert.deepEqual(calls[1].params, { chat_id: 100000000, message_id: 50, text: "done" });
  });

  test("unmatched callback data is a no-op", async () => {
    const { bot, calls } = makeBot(() => ({ ok: true, result: true }));
    let called = false;
    bot.action(/toggle (\d+)/, async () => {
      called = true;
    });

    await bot.handleUpdate({
      update_id: 9,
      callback_query: { id: "cb1", data: "something else", message: { message_id: 50, chat } },
    });

    assert.equal(called, false);
    assert.equal(calls.length, 0);
  });

  test("handler errors go to the registered error handler", async () => {
    const { bot, calls } = makeBot(() => ({ ok: true, result: { message_id: 11, chat } }));
    const errors: string[] = [];
    bot.onError(async (ctx, error) => {
      errors.push(String(error));
      await ctx.reply("failed");
    });
    bot.command("boom", async () => {
      throw new Error("kaboom");
    });

    await bot.handleUpdate(textUpdate("/boom"));

    assert.deepEqual(errors, ["Error: kaboom"]);
    assert.equal(calls[0].params?.text, "failed");
  });
});

describe("polling", () => {
  test("launch: getMe, deleteWebhook, retry on 500, dispatch, offset advance, stop syncs offset", async () => {
    const holder: { bot?: TelegramBot } = {};
    let pollCalls = 0;
    const offsets: unknown[] = [];
    const { bot, calls } = makeBot((call) => {
      if (call.method === "getMe") {
        return { ok: true, result: { id: 1, username: "mybot" } };
      }
      if (call.method === "deleteWebhook") {
        return { ok: true, result: true };
      }
      if (call.method === "sendMessage") {
        return { ok: true, result: { message_id: 99, chat } };
      }
      if (call.method === "getUpdates") {
        if (call.params?.limit === 1) {
          return { ok: true, result: [] };
        }
        pollCalls += 1;
        offsets.push(call.params?.offset);
        if (pollCalls === 1) {
          return {
            ok: false,
            error_code: 500,
            description: "Internal Server Error",
            parameters: { retry_after: 0 },
          };
        }
        if (pollCalls === 2) {
          return { ok: true, result: [textUpdate("hello", 10)] };
        }
        holder.bot?.stop();
        return { ok: true, result: [] };
      }
      return { ok: true, result: true };
    });
    holder.bot = bot;

    const seen: string[] = [];
    bot.on("text", async (ctx) => {
      seen.push(ctx.message.text);
      await ctx.reply("got it");
    });

    await bot.launch();

    assert.deepEqual(seen, ["hello"]);
    assert.deepEqual(offsets, [0, 0, 11]);
    assert.deepEqual(
      calls.slice(0, 2).map((c) => c.method),
      ["getMe", "deleteWebhook"],
    );
    const syncCall = calls[calls.length - 1];
    assert.equal(syncCall.method, "getUpdates");
    assert.deepEqual(syncCall.params, { offset: 11, limit: 1 });
  });

  test("launch rejects on 409 and does not sync offset", async () => {
    let pollCalls = 0;
    const { bot } = makeBot((call) => {
      if (call.method === "getMe") {
        return { ok: true, result: { id: 1, username: "mybot" } };
      }
      if (call.method === "deleteWebhook") {
        return { ok: true, result: true };
      }
      pollCalls += 1;
      return {
        ok: false,
        error_code: 409,
        description: "Conflict: terminated by other getUpdates request",
      };
    });

    await assert.rejects(bot.launch(), (e: unknown) => {
      assert.ok(e instanceof TelegramError);
      assert.equal(e.code, 409);
      return true;
    });
    assert.equal(pollCalls, 1);
  });
});

describe("multipart uploads", () => {
  test("sendPhoto posts FormData with fields and file", async () => {
    const { bot, calls } = makeBot(() => ({ ok: true, result: { message_id: 60, chat } }));

    await bot.sendPhoto(
      100000000,
      { buffer: new Uint8Array([1, 2, 3]), filename: "a.png", contentType: "image/png" },
      {
        reply_parameters: { message_id: 50, allow_sending_without_reply: true },
        disable_notification: true,
      },
    );

    assert.equal(calls[0].method, "sendPhoto");
    const form = calls[0].form;
    assert.ok(form);
    assert.equal(form.get("chat_id"), "100000000");
    assert.equal(form.get("disable_notification"), "true");
    assert.deepEqual(JSON.parse(String(form.get("reply_parameters"))), {
      message_id: 50,
      allow_sending_without_reply: true,
    });
    const photo = form.get("photo") as File;
    assert.equal(photo.name, "a.png");
    assert.equal(photo.type, "image/png");
    assert.deepEqual([...new Uint8Array(await photo.arrayBuffer())], [1, 2, 3]);
  });

  test("sendMediaGroup references attach:// files", async () => {
    const { bot, calls } = makeBot(() => ({ ok: true, result: [{ message_id: 60, chat }] }));
    const file = (filename: string) => ({
      buffer: new Uint8Array([9]),
      filename,
      contentType: "image/png",
    });

    await bot.sendMediaGroup(100000000, [file("1.png"), file("2.png")], {
      disable_notification: false,
    });

    const form = calls[0].form;
    assert.ok(form);
    assert.deepEqual(JSON.parse(String(form.get("media"))), [
      { type: "photo", media: "attach://file0" },
      { type: "photo", media: "attach://file1" },
    ]);
    assert.equal((form.get("file0") as File).name, "1.png");
    assert.equal((form.get("file1") as File).name, "2.png");
  });

  test("upload errors surface as TelegramError", async () => {
    const { bot } = makeBot(() => ({
      ok: false,
      error_code: 400,
      description: "Bad Request: IMAGE_PROCESS_FAILED",
    }));

    await assert.rejects(
      bot.sendPhoto(1, { buffer: new Uint8Array([1]), filename: "x.png" }),
      (e: unknown) => {
        assert.ok(e instanceof TelegramError);
        assert.equal(e.code, 400);
        return true;
      },
    );
  });
});
