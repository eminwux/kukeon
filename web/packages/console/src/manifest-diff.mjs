// Line diff of two manifests, for cell drift (#1768) and team updates (#1849). Manifests are usually a few hundred
// lines, so a plain longest-common-subsequence table is fast enough and needs no dependency. The table grows with
// the product of the two sides, so at most maxAlignedLines of each are aligned.
const maxAlignedLines = 2000;

function lines(text) {
  if (!text) return [];
  const out = text.split("\n");
  if (out[out.length - 1] === "") out.pop();
  return out;
}

// diffLines aligns the lines of left and right into rows: "same" lines appear on both sides, a run of removed
// lines followed by added lines pairs up as "changed" rows, and what is left over is "removed" (left only) or
// "added" (right only). Line numbers are 1-based. When what follows the common first lines is over
// maxAlignedLines, the common last lines are set aside too. If the rest is still over it, the rest is not aligned:
// all of its left lines are removed and all of its right lines added.
export function diffLines(left, right) {
  const a = lines(left);
  const b = lines(right);
  const n = a.length;
  const m = b.length;
  let start = 0;
  while (start < n && start < m && a[start] === b[start]) start++;
  // The lines to align end at endA and endB. Setting common last lines aside can choose another, equally long
  // alignment, so it is only done over the limit.
  let endA = n;
  let endB = m;
  const over = () => endA - start > maxAlignedLines || endB - start > maxAlignedLines;
  if (over()) {
    while (endA > start && endB > start && a[endA - 1] === b[endB - 1]) {
      endA--;
      endB--;
    }
  }
  const align = !over();
  const rowsA = align ? endA - start : 0;
  const rowsB = align ? endB - start : 0;
  // lcs[i][j] is the length of the longest common subsequence of a[start+i:endA] and b[start+j:endB].
  const lcs = Array.from({ length: rowsA + 1 }, () => new Uint32Array(rowsB + 1));
  for (let i = rowsA - 1; i >= 0; i--) {
    for (let j = rowsB - 1; j >= 0; j--) {
      lcs[i][j] = a[start + i] === b[start + j] ? lcs[i + 1][j + 1] + 1 : Math.max(lcs[i + 1][j], lcs[i][j + 1]);
    }
  }

  const rows = [];
  let removed = [];
  let added = [];
  const flush = () => {
    const paired = Math.min(removed.length, added.length);
    for (let k = 0; k < paired; k++) rows.push({ kind: "changed", left: removed[k].text, leftNo: removed[k].no, right: added[k].text, rightNo: added[k].no });
    for (const line of removed.slice(paired)) rows.push({ kind: "removed", left: line.text, leftNo: line.no });
    for (const line of added.slice(paired)) rows.push({ kind: "added", right: line.text, rightNo: line.no });
    removed = [];
    added = [];
  };
  const same = (i, j) => rows.push({ kind: "same", left: a[i], leftNo: i + 1, right: b[j], rightNo: j + 1 });
  for (let k = 0; k < start; k++) same(k, k);
  let i = start;
  let j = start;
  while (i < endA || j < endB) {
    if (align && i < endA && j < endB && a[i] === b[j]) {
      flush();
      same(i, j);
      i++;
      j++;
    } else if (j >= endB || (i < endA && (!align || lcs[i - start + 1][j - start] >= lcs[i - start][j - start + 1]))) {
      removed.push({ text: a[i], no: i + 1 });
      i++;
    } else {
      added.push({ text: b[j], no: j + 1 });
      j++;
    }
  }
  flush();
  for (; i < n; i++, j++) same(i, j);
  return rows;
}

// hasChanges reports whether any row differs between the two sides.
export function hasChanges(rows) {
  return rows.some(row => row.kind !== "same" && row.kind !== "fold");
}

// compact keeps `context` unchanged lines around every change and folds the rest of each unchanged run into one
// {kind: "fold", count, rows} row; rows holds the hidden lines so the view can expand the fold. A run of a single
// hidden line is shown as it is, since a fold row would take the same space.
export function compact(rows, context = 3) {
  const out = [];
  let start = 0;
  while (start < rows.length) {
    if (rows[start].kind !== "same") {
      out.push(rows[start]);
      start++;
      continue;
    }
    let end = start;
    while (end < rows.length && rows[end].kind === "same") end++;
    const run = rows.slice(start, end);
    const keepHead = start === 0 ? 0 : context;
    const keepTail = end === rows.length ? 0 : context;
    if (run.length - keepHead - keepTail > 1) {
      out.push(...run.slice(0, keepHead));
      const hidden = run.slice(keepHead, run.length - keepTail);
      out.push({ kind: "fold", count: hidden.length, rows: hidden });
      out.push(...run.slice(run.length - keepTail));
    } else {
      out.push(...run);
    }
    start = end;
  }
  return out;
}

// expandFold replaces the fold row at index with the lines it hides.
export function expandFold(rows, index) {
  const fold = rows[index];
  if (!fold || fold.kind !== "fold") return rows;
  return [...rows.slice(0, index), ...fold.rows, ...rows.slice(index + 1)];
}

// The one-line restart outcome for a drift's change class.
export function restartOutcome(changeType) {
  switch (changeType) {
    case "breaking": return "Restart will recreate the cell";
    case "additive":
    case "compatible": return "Restart will update in place";
    case "none": return "Restart will record the new render inputs; the cell spec does not change";
    default: return "";
  }
}
