export function greeting(date = new Date()) {
  const h = date.getHours();
  return h < 5 ? "夜深了" : h < 11 ? "早上好" : h < 13 ? "中午好" : h < 18 ? "下午好" : "晚上好";
}

// Local midnights can be 23 or 25 hours apart.
export const startOfDay = (time, offset = 0) => new Date(time).setHours(offset * 24, 0, 0, 0);

export function relativeDay(time, now) {
  const day = startOfDay(time);
  return day === startOfDay(now) ? "今天" : day === startOfDay(now, -1) ? "昨天" : "";
}

export function calendarDate(date, now) {
  const year = date.getFullYear() === new Date(now).getFullYear() ? "" : date.getFullYear() + "年";
  return year + (date.getMonth() + 1) + "月" + date.getDate() + "日";
}

export const pad = n => String(n).padStart(2, "0");
export function timeLabel(time) {
  const date = new Date(time);
  return pad(date.getHours()) + ":" + pad(date.getMinutes());
}

export function momentLabel(time, now = Date.now()) {
  const date = new Date(time);
  if (Number.isNaN(date.valueOf())) return "";
  return (relativeDay(date, now) || calendarDate(date, now)) + " " + timeLabel(date);
}

export function monthDayTime(date, timeZone) {
  if (timeZone === undefined) return {
    month: date.getMonth() + 1, day: date.getDate(), hour: pad(date.getHours()), minute: pad(date.getMinutes()),
  };
  return Object.fromEntries(new Intl.DateTimeFormat("en-US", {
    month: "numeric", day: "numeric", hour: "2-digit", minute: "2-digit", hourCycle: "h23", timeZone,
  }).formatToParts(date).map((part) => [part.type, part.value]));
}

export function shortDateTime(value) {
  const date = new Date(value ?? "");
  if (Number.isNaN(date.valueOf())) return "";
  const { month, day, hour, minute } = monthDayTime(date);
  return `${month}/${day} ${hour}:${minute}`;
}

export function formatWhen(value, timeZone) {
  const date = new Date(value || "");
  if (Number.isNaN(date.valueOf())) return "";
  const {month, day, hour, minute} = monthDayTime(date, timeZone);
  return `${month}月${day}日 ${hour}:${minute}`;
}
