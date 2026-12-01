export type DocumentTarget = { name: string; scope: string[] };
export function newBlueprintDocument(name: string, scope: string[]): string;
export function hasTarget(text: string, target: DocumentTarget): boolean;
export function retarget(text: string, from: DocumentTarget, to: DocumentTarget): string;
