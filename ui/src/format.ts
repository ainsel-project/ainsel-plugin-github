// The three ways the work screens say what a run cost and how long it took. They live here
// rather than inside one page because the same numbers appear on the now page and on an
// item's own page, and an agent time written `3m 5s` in one place and `185000ms` in another
// reads like two different things.

// formatDuration says a length of agent time in the largest unit that still leaves
// something to say: `42s` under a minute, `3m 05s` under an hour, `1h 02m` beyond it. The
// short unit is zero-padded so a column of them lines up and reads as a time rather than
// two numbers.
export function formatDuration(ms: number): string {
  const total = Math.floor(ms / 1000);
  if (total < 60) return `${total}s`;
  const minutes = Math.floor(total / 60);
  if (minutes < 60) return `${minutes}m ${pad(total % 60)}s`;
  return `${Math.floor(minutes / 60)}h ${pad(minutes % 60)}m`;
}

// formatCost says what a run cost, or that nobody knows. A cost the hub could not
// price is not zero: an agent that ran out of quota and an agent that ran for free
// look the same under a `$0.00`, and the first is the one the admin needs to see.
export function formatCost(costUsd: number | null | undefined, known: boolean): string {
  if (!known || costUsd === null || costUsd === undefined) return DASH;
  return `$${costUsd.toFixed(2)}`;
}

// formatRelative says how long ago something happened, in the coarsest step that
// still distinguishes it from what came before: `just now`, `5 min ago`, `3 h ago`,
// `2 d ago`. The caller passes `now` so a screen that renders several of these
// agrees with itself, and so a test can fix the clock instead of racing it.
export function formatRelative(iso: string, now: Date): string {
  const then = new Date(iso).getTime();
  const elapsed = now.getTime() - then;
  if (elapsed < 60_000) return "just now";
  const minutes = Math.floor(elapsed / 60_000);
  if (minutes < 60) return `${minutes} min ago`;
  const hours = Math.floor(minutes / 60);
  if (hours < 24) return `${hours} h ago`;
  return `${Math.floor(hours / 24)} d ago`;
}

// The quiet answer for "nothing to show here". A blank cell reads as a rendering
// that failed; a dash says the screen looked and found nothing.
export const DASH = "—";

function pad(n: number): string {
  return String(n).padStart(2, "0");
}

// formatSince says how long a span of time is in the one or two units a glance
// needs: `12s`, `3m`, `1h 05m`. It is the compact sibling of formatDuration for the
// live labels (`running 3m`, `updated 12s ago`), where formatDuration's trailing
// seconds would be noise once the span is more than a minute.
export function formatSince(ms: number): string {
  const total = Math.max(0, Math.floor(ms / 1000));
  if (total < 60) return `${total}s`;
  const minutes = Math.floor(total / 60);
  if (minutes < 60) return `${minutes}m`;
  return `${Math.floor(minutes / 60)}h ${pad(minutes % 60)}m`;
}
