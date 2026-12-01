export type HeadingAction = { label: string; route: string };
export type HeadingRoute = { view: string; scope: string[]; parent?: string[]; connector?: string; section?: string; action?: string };
export function headingAction(route: HeadingRoute): HeadingAction | undefined;
