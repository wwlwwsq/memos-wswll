import { act, renderHook, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { useAskMemos } from "@/hooks/useAskMemos";
import { AskStatus } from "@/types/proto/api/ask_service_pb";

const mocks = vi.hoisted(() => ({ askMemos: vi.fn() }));

vi.mock("@/connect", () => ({
  askServiceClient: { askMemos: mocks.askMemos },
}));

const evidence = {
  number: 1,
  memo: "memos/abc",
  snippet: "kyoto temples",
  tags: [],
  sources: ["vector"],
  vectorRank: 1,
  keywordRank: 0,
  score: 0.5,
};

describe("useAskMemos", () => {
  beforeEach(() => {
    mocks.askMemos.mockReset();
  });

  it("collects evidence, text deltas and conclusion into one turn", async () => {
    async function* stream() {
      yield { event: { case: "evidence", value: { items: [evidence] } } };
      yield { event: { case: "textDelta", value: "Kyoto " } };
      yield { event: { case: "textDelta", value: "temples [1]." } };
      yield { event: { case: "conclusion", value: { status: AskStatus.ANSWERED, citedNumbers: [1] } } };
    }
    mocks.askMemos.mockReturnValue(stream());
    const { result } = renderHook(() => useAskMemos());

    await act(async () => {
      await result.current.ask("  kyoto temples  ");
    });

    expect(mocks.askMemos).toHaveBeenCalledWith({ query: "kyoto temples" }, { signal: expect.any(AbortSignal) });
    expect(result.current.pending).toBe(false);
    expect(result.current.turns).toHaveLength(1);
    expect(result.current.turns[0]).toMatchObject({
      question: "kyoto temples",
      evidence: [evidence],
      answer: "Kyoto temples [1].",
      pending: false,
      stopped: false,
    });
    expect(result.current.turns[0].conclusion?.status).toBe(AskStatus.ANSWERED);
    expect(result.current.turns[0].conclusion?.citedNumbers).toEqual([1]);
    expect(result.current.turns[0].error).toBeUndefined();
  });

  it("ignores a blank question", async () => {
    const { result } = renderHook(() => useAskMemos());

    await act(async () => {
      await result.current.ask("   ");
    });

    expect(mocks.askMemos).not.toHaveBeenCalled();
    expect(result.current.turns).toEqual([]);
  });

  it("keeps the partial answer and reports a failure", async () => {
    async function* failing() {
      yield { event: { case: "textDelta", value: "Partial" } };
      throw new Error("provider unavailable");
    }
    mocks.askMemos.mockReturnValue(failing());
    const { result } = renderHook(() => useAskMemos());

    await act(async () => {
      await result.current.ask("kyoto");
    });

    expect(result.current.turns[0]).toMatchObject({
      answer: "Partial",
      error: "provider unavailable",
      pending: false,
      stopped: false,
    });
    expect(result.current.pending).toBe(false);
  });

  it("stops an answer in flight and ignores another question until it stops", async () => {
    let signal: AbortSignal | undefined;
    async function* slow() {
      yield { event: { case: "textDelta", value: "Partial" } };
      await new Promise<never>((_resolve, reject) => {
        signal?.addEventListener("abort", () => reject(new DOMException("Aborted", "AbortError")));
      });
    }
    mocks.askMemos.mockImplementation((_request: unknown, options?: { signal?: AbortSignal }) => {
      signal = options?.signal;
      return slow();
    });
    const { result } = renderHook(() => useAskMemos());

    let running: Promise<void> | undefined;
    act(() => {
      running = result.current.ask("kyoto");
    });
    await waitFor(() => expect(result.current.turns[0]?.answer).toBe("Partial"));
    expect(result.current.pending).toBe(true);

    await act(async () => {
      await result.current.ask("another question");
    });
    expect(mocks.askMemos).toHaveBeenCalledTimes(1);

    act(() => {
      result.current.stop();
    });
    await act(async () => {
      await running;
    });

    expect(signal?.aborted).toBe(true);
    expect(result.current.turns).toHaveLength(1);
    expect(result.current.turns[0]).toMatchObject({ answer: "Partial", stopped: true, pending: false });
    expect(result.current.turns[0].error).toBeUndefined();
    expect(result.current.pending).toBe(false);
  });
});
