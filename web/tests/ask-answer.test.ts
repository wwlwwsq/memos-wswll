import { describe, expect, it } from "vitest";
import { speakableAnswer, splitAnswerCitations } from "@/lib/ask-answer";

describe("splitAnswerCitations", () => {
  it("keeps an answer without citations as one text segment", () => {
    expect(splitAnswerCitations("Plain answer.", 3)).toEqual([{ type: "text", text: "Plain answer." }]);
  });

  it("returns no segments for an empty answer", () => {
    expect(splitAnswerCitations("", 2)).toEqual([]);
  });

  it("splits text around citations and reads grouped numbers", () => {
    expect(splitAnswerCitations("A [1], B [2, 1] and C [3].", 3)).toEqual([
      { type: "text", text: "A " },
      { type: "citation", numbers: [1] },
      { type: "text", text: ", B " },
      { type: "citation", numbers: [2, 1] },
      { type: "text", text: " and C " },
      { type: "citation", numbers: [3] },
      { type: "text", text: "." },
    ]);
  });

  it("deduplicates repeated numbers inside one citation", () => {
    expect(splitAnswerCitations("Seen [2, 2].", 2)).toEqual([
      { type: "text", text: "Seen " },
      { type: "citation", numbers: [2] },
      { type: "text", text: "." },
    ]);
  });

  it("leaves out-of-range, zero and mixed citations as written", () => {
    expect(splitAnswerCitations("Bad [0], [4] and mixed [1, 4].", 3)).toEqual([{ type: "text", text: "Bad [0], [4] and mixed [1, 4]." }]);
  });

  it("keeps an invalid citation as text before a valid one", () => {
    expect(splitAnswerCitations("[9] then [1]", 1)).toEqual([
      { type: "text", text: "[9] then " },
      { type: "citation", numbers: [1] },
    ]);
  });

  it("treats every citation as text when there is no evidence", () => {
    expect(splitAnswerCitations("Answer [1].", 0)).toEqual([{ type: "text", text: "Answer [1]." }]);
  });
});

describe("speakableAnswer", () => {
  it("strips citations, markdown markers and extra whitespace", () => {
    expect(speakableAnswer("  **Kyoto** has temples [1] and tea [2, 3].  ")).toBe("Kyoto has temples and tea.");
  });

  it("removes spaces left before punctuation", () => {
    expect(speakableAnswer("Done [1]，然后继续。 [2]")).toBe("Done，然后继续。");
  });

  it("returns an empty string for blank input", () => {
    expect(speakableAnswer("  [1]  ")).toBe("");
  });
});
