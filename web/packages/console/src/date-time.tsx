// One date format across the console (#1952): the browser's locale date and time, with the exact value in the
// <time> element's dateTime. Images, schedules, reports and resource pages all show dates this way.
export function formatDateTime(value: string | number | Date): string {
  return new Date(value).toLocaleString();
}

export function DateTime({ value }: { value: string }) {
  return <time dateTime={value}>{formatDateTime(value)}</time>;
}
