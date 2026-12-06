import type { ReactNode } from "react";
import { Button, CollectionState, Notice, Pagination, buttonClass, type CollectionStateKind } from "@kukeon/ui";
import { failureTitle, type Failure } from "./request";
import { routeHref } from "./router";

// The parts every Manage list shares (#1952): one page size, one count, the four collection states and the
// notice of a list whose last refresh failed. A list shows its count once: beside its search while the rows
// fit on one page, else in the pagination bar, which a list of one page does not show.

export const pageSize = 25;

export function pageCount(total: number): number {
  return Math.max(1, Math.ceil(total / pageSize));
}

// The page a list shows once its rows changed under it: the last page that still has rows.
export function shownPage(page: number, total: number): number {
  return Math.min(page, pageCount(total) - 1);
}

export function pageRows<T>(rows: T[], page: number): T[] {
  return rows.slice(page * pageSize, (page + 1) * pageSize);
}

// ResultCount is the count beside the search of a list whose rows fit on one page.
export function ResultCount({ count }: { count: number }) {
  return count > 0 && count <= pageSize ? <span className="result-count">{count} {count === 1 ? "result" : "results"}</span> : null;
}

// ListPagination is the pagination bar of a list longer than one page, and nothing otherwise.
export function ListPagination({ page, count, label, onPage }: { page: number; count: number; label: string; onPage: (page: number) => void }) {
  return count > pageSize ? <Pagination page={page} pageSize={pageSize} total={count} label={label} onPage={onPage} /> : null;
}

// collectionState is what a list shows instead of rows: nothing while it has rows to show. A list that has
// never loaded is loading, or failed when its read did; so is one whose refresh failed with no rows to keep, as
// "empty" would be a guess. A loaded list without rows is empty, or shows no results when the search and
// filters hide every row.
export function collectionState({ loaded, error, total, matching }: { loaded: boolean; error?: Failure; total: number; matching: number }): CollectionStateKind | undefined {
  if (!loaded || error && !total) return error ? "failed" : "loading";
  if (matching > 0) return undefined;
  return total > 0 ? "no-results" : "empty";
}

// CreateLink is the create action an empty list offers: the same route as the page's New <kind>, drawn as a
// secondary button, so the heading's stays the page's one filled button.
export function CreateLink({ label, route }: { label: string; route: string }) {
  return <a className={buttonClass({})} href={routeHref(route)}>{label}</a>;
}

// ListState draws a collection state. noun is the plural the state names (volumes), about says what the kind is,
// create is the empty list's action, onClear resets the search and filters, and onRetry reads the list again.
export function ListState({ state, noun, about, create, error, onClear, onRetry }: {
  state: CollectionStateKind | undefined;
  noun: string;
  about?: ReactNode;
  create?: ReactNode;
  error?: Failure;
  onClear: () => void;
  onRetry: () => void;
}) {
  if (!state) return null;
  const detail = state === "failed" ? error && `${failureTitle(error)}: ${error.message}`
    : state === "empty" ? about
    : state === "no-results" ? "Nothing matches the search and filters." : undefined;
  const action = state === "empty" ? create
    : state === "no-results" ? <Button onClick={onClear}>Clear search</Button>
    : state === "failed" ? <Button onClick={onRetry}>Try again</Button> : undefined;
  return <CollectionState state={state} noun={noun} detail={detail} action={action} />;
}

// StaleNotice is a list's one notice when a refresh failed but the rows of an earlier read are still shown.
export function StaleNotice({ error, noun, onRetry }: { error?: Failure; noun: string; onRetry: () => void }) {
  if (!error) return null;
  return <Notice tone="warning" title={`The ${noun} shown may be out of date`} action={<Button onClick={onRetry}>Try again</Button>}>
    <p>{failureTitle(error)}: {error.message}</p>
  </Notice>;
}
