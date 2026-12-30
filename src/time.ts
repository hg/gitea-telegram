import { Holiday, loadHolidays } from "./holidays";
import { timeout } from "./timeout";

const enum DayOfWeek {
  Monday = 1,
  Tuesday = 2,
  Wednesday = 3,
  Thursday = 4,
  Friday = 5,
  Saturday = 6,
  Sunday = 7,
}

const holidays: Holiday[] = [];

export async function updateHolidays() {
  try {
    const response = await loadHolidays();
    holidays.splice(0);
    holidays.push(...response);
    setTimeout(updateHolidays, 2 * timeout.week);
  } catch (e) {
    console.error("could not update holidays", e);
    setTimeout(updateHolidays, 3 * timeout.hour);
  }
}

export function isTimeOff() {
  const now = Temporal.Now.plainDateTimeISO("Asia/Almaty");

  // Проверяем субботу/воскресенье
  if (now.dayOfWeek === DayOfWeek.Saturday || now.dayOfWeek === DayOfWeek.Sunday) {
    console.debug("day off found");
    return true;
  }

  // Проверяем раннее утро/вечер
  if (now.hour < 8 || now.hour >= 19) {
    console.debug("outside of working hours");
    return true;
  }

  // Проверяем, праздник ли сегодня
  // Google all-day events: end date is exclusive.
  const today = now.toPlainDate();
  for (const { from, to, title } of holidays) {
    if (
      Temporal.PlainDate.compare(today, from) >= 0 &&
      Temporal.PlainDate.compare(today, to) < 0
    ) {
      console.debug("holiday found", title);
      return true;
    }
  }

  // Рабочее время
  return false;
}
