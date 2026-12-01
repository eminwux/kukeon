export type HeadingAction = { label: string; route: string };
export function headingAction(route: { view: string; scope: string[]; parent?: string[] }): HeadingAction | undefined;
