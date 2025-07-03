import { Holiday, loadHolidays } from "./holidays";
import { timeout } from "./timeout";
import { DateTime } from "luxon";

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
  const now = DateTime.now().setZone("Asia/Almaty");

  // Проверяем субботу/воскресенье
  if (now.weekday === DayOfWeek.Saturday || now.weekday === DayOfWeek.Sunday) {
    console.debug("day off found");
    return true;
  }

  // Проверяем раннее утро/вечер
  if (now.hour < 8 || now.hour >= 19) {
    console.debug("outside of working hours");
    return true;
  }

  // Проверяем, праздник ли сегодня
  for (const { from, to, title } of holidays) {
    if (now >= from && now <= to) {
      console.debug("holiday found", title);
      return true;
    }
  }

  // Рабочее время
  return false;
}
