export type AnswerSegment = { type: "text"; text: string } | { type: "citation"; numbers: number[] };

const citationPattern = /\[(\d+(?:\s*,\s*\d+)*)\]/g;

/**
 * Splits an answer into text and the citations that point at evidence. A
 * bracket group becomes a citation only when every number in it names a piece
 * of evidence the answer was given; anything else stays as written.
 */
export const splitAnswerCitations = (answer: string, evidenceCount: number): AnswerSegment[] => {
  const segments: AnswerSegment[] = [];
  let cursor = 0;

  for (const match of answer.matchAll(citationPattern)) {
    const start = match.index ?? 0;
    const numbers = [...new Set((match[1] ?? "").split(",").map((part) => Number.parseInt(part.trim(), 10)))];
    if (!numbers.every((number) => number >= 1 && number <= evidenceCount)) continue;
    if (start > cursor) segments.push({ type: "text", text: answer.slice(cursor, start) });
    segments.push({ type: "citation", numbers });
    cursor = start + match[0].length;
  }

  if (cursor < answer.length) segments.push({ type: "text", text: answer.slice(cursor) });
  return segments;
};

/**
 * Turns an answer into plain text for read-aloud playback: citation markers
 * and Markdown emphasis would otherwise be spoken as symbols.
 */
export const speakableAnswer = (answer: string): string =>
  answer
    .replace(citationPattern, "")
    .replace(/[*`#]+/g, " ")
    .replace(/\s+/g, " ")
    .replace(/\s+([,.!?;:，。！？；：])/g, "$1")
    .trim();
