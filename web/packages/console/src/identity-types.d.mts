import type { Connector } from "./connectors.mjs";

export const kindLogin: string;
export const kindHost: string;
export const kindSecret: string;
export const kindType: string;
export const kindImport: string;
export type TypeCard = { id: string; key: string; kind: string; connector: string; heading: string; description: string; method?: string; secretType?: string; note?: string };
export type TypeGroup = { connector: string; title: string; cards: TypeCard[] };
export type WizardStart = { step: 1 | 2; card: TypeCard | undefined; connector: string; groups: TypeGroup[] };

export function cardsOf(connector: Connector | undefined): TypeCard[];
export function typeGroups(connectors: Connector[] | undefined, connector?: string): TypeGroup[];
export function findCard(connectors: Connector[] | undefined, id: string | undefined): TypeCard | undefined;
export function wizardStart(connectors: Connector[] | undefined, route?: { filter?: string; type?: string; action?: string }): WizardStart;
