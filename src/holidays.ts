import * as https from "https";
import { googleApiKey } from "./consts";
import { Buffer } from "buffer";
import { DateTime } from "luxon";

export interface Holiday {
  from: DateTime;
  to: DateTime;
  title: string;
}

interface HolidaysResponse {
  kind: "calendar#events";
  timeZone: string;
  items: HolidayItem[];
}

interface HolidayItem {
  kind: "calendar#event";
  summary: string;
  start: {
    date: string;
  };
  end: {
    date: string;
  };
}

function mapResponse(response: HolidaysResponse): Holiday[] {
  return response.items.map((item) => ({
    title: item.summary,
    from: DateTime.fromISO(item.start.date),
    to: DateTime.fromISO(item.end.date),
  }));
}

async function processResult(buffer: Buffer) {
  const json = buffer.toString("utf8");
  if (!json) {
    throw new Error("empty response");
  }

  const response: HolidaysResponse = JSON.parse(json);
  if (!response) {
    throw new Error("could not parse response");
  }

  return mapResponse(response);
}

export function loadHolidays(): Promise<Holiday[]> {
  if (!googleApiKey) {
    return Promise.resolve([]);
  }

  const url = `https://www.googleapis.com/calendar/v3/calendars/ru.kz%23holiday%40group.v.calendar.google.com/events?key=${googleApiKey}`;

  return new Promise((resolve, reject) => {
    https.get(url, (response) => {
      const chunks: Uint8Array[] = [];
      response.on("data", (chunk) => chunks.push(chunk));
      response.on("end", () =>
        processResult(Buffer.concat(chunks)).then(resolve).catch(reject)
      );
      response.on("error", (err) => reject(err));
    });
  });
}
