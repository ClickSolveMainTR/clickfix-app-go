/** YYYY-MM-DD to local midnight: whole days follow the wall calendar. */
export function calendarDay(day: string): Date {
  const [y, m, d] = day.split("-").map(Number);
  return new Date(y, m - 1, d);
}

/** The API's inclusive last day as the views' exclusive end. */
export function calendarEnd(lastDay: string): Date {
  const end = calendarDay(lastDay);
  end.setDate(end.getDate() + 1);
  return end;
}
