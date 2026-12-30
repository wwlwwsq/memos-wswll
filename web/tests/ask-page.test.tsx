import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { fireEvent, render, screen, within } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { AskTurn } from "@/hooks/useAskMemos";
import Ask from "@/pages/Ask";
import { type AskConclusion, type AskEvidence, AskStatus } from "@/types/proto/api/ask_service_pb";

const state = vi.hoisted(() => ({
  user: { name: "users/alice" } as { name: string } | undefined,
  instance: { profile: {} } as { profile: { aiFeatures?: { semanticSearch?: boolean; tagSuggestions?: boolean } } },
  hook: {
    turns: [] as AskTurn[],
    pending: false,
    ask: vi.fn(),
    stop: vi.fn(),
  },
}));

vi.mock("@/contexts/InstanceContext", () => ({
  useInstance: () => state.instance,
}));

vi.mock("@/hooks/useCurrentUser", () => ({
  default: () => state.user,
}));

vi.mock("@/hooks/useAskMemos", () => ({
  useAskMemos: () => state.hook,
}));

vi.mock("@/i18n", () => ({
  default: { language: "en" },
}));

vi.mock("@/utils/i18n", () => ({
  useTranslate: () => (key: string, params?: { rank?: number; number?: number }) => {
    if (params?.rank !== undefined) return `${key} ${params.rank}`;
    if (params?.number !== undefined) return `${key} ${params.number}`;
    return key;
  },
}));

const makeEvidence = (overrides: Partial<AskEvidence>): AskEvidence =>
  ({
    number: 1,
    memo: "memos/abc",
    snippet: "kyoto temples",
    tags: [],
    sources: [],
    vectorRank: 0,
    keywordRank: 0,
    score: 0.5,
    ...overrides,
  }) as unknown as AskEvidence;

const makeTurn = (overrides: Partial<AskTurn>): AskTurn => ({
  id: 1,
  question: "Where are the temples?",
  evidence: [],
  answer: "",
  pending: false,
  stopped: false,
  ...overrides,
});

const renderAsk = () =>
  render(
    <MemoryRouter>
      <Ask />
    </MemoryRouter>,
  );

describe("<Ask>", () => {
  beforeEach(() => {
    state.user = { name: "users/alice" };
    state.instance = { profile: { aiFeatures: { semanticSearch: true, tagSuggestions: true } } };
    state.hook = { turns: [], pending: false, ask: vi.fn(async () => {}), stop: vi.fn() };
  });

  it("explains when the instance cannot answer yet", () => {
    state.instance = { profile: {} };
    renderAsk();

    expect(screen.getByRole("heading", { name: "ask.title" })).toBeInTheDocument();
    expect(screen.getByRole("status")).toHaveTextContent("ask.unavailable");
    expect(screen.queryByText("ask.empty")).not.toBeInTheDocument();
    expect(screen.getByRole("textbox", { name: "ask.input-placeholder" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "ask.submit" })).toBeDisabled();
  });

  it("asks the trimmed question and clears the field", () => {
    const ask = vi.fn(async () => {});
    state.hook = { turns: [], pending: false, ask, stop: vi.fn() };
    renderAsk();

    expect(screen.getByText("ask.empty")).toBeInTheDocument();
    const input = screen.getByRole("textbox", { name: "ask.input-placeholder" });
    const submit = screen.getByRole("button", { name: "ask.submit" });
    expect(submit).toBeDisabled();

    fireEvent.change(input, { target: { value: "  kyoto temples  " } });
    fireEvent.click(submit);

    expect(ask).toHaveBeenCalledWith("kyoto temples");
    expect(input).toHaveValue("");
    expect(input).not.toBeDisabled();
  });

  it("shows the thinking state and stops a pending answer", () => {
    const stop = vi.fn();
    state.hook = { turns: [makeTurn({ pending: true })], pending: true, ask: vi.fn(), stop };
    renderAsk();

    expect(screen.getByText("ask.thinking")).toBeInTheDocument();
    // A loading button ignores presses while showing its spinner, without leaving the tab order mid-request.
    expect(screen.getByRole("button", { name: "ask.submit" })).toHaveAttribute("aria-disabled", "true");

    fireEvent.click(screen.getByRole("button", { name: "ask.stop" }));
    expect(stop).toHaveBeenCalledOnce();
  });

  it("renders the streamed answer with citation links and evidence", () => {
    const first = makeEvidence({
      number: 1,
      memo: "memos/abc",
      snippet: "kyoto temples",
      tags: ["travel"],
      sources: ["vector", "keyword"],
      vectorRank: 1,
      keywordRank: 2,
      createTime: timestampFromDate(new Date(Date.UTC(2025, 0, 5))),
    });
    const second = makeEvidence({ number: 2, memo: "memos/def", snippet: "sourdough bread", sources: ["keyword"], keywordRank: 1 });
    const conclusion = { status: AskStatus.ANSWERED, citedNumbers: [1] } as unknown as AskConclusion;
    state.hook = {
      turns: [
        makeTurn({
          evidence: [first, second],
          answer: "Kyoto has temples [1] and bread [2]. Mixed [2, 9].",
          conclusion,
        }),
      ],
      pending: false,
      ask: vi.fn(),
      stop: vi.fn(),
    };
    renderAsk();

    expect(screen.getByRole("heading", { name: "Where are the temples?" })).toBeInTheDocument();
    const answer = screen.getByText(/Kyoto has temples/).closest("p");
    expect(answer).toHaveTextContent("Kyoto has temples [1] and bread [2]. Mixed [2, 9].");
    expect(screen.getByRole("link", { name: "ask.citation-label 1" })).toHaveAttribute("href", "/memos/abc");
    expect(screen.getByRole("link", { name: "ask.citation-label 2" })).toHaveAttribute("href", "/memos/def");
    // The bracket with an unknown number stays text rather than linking anywhere.
    expect(screen.queryByRole("link", { name: "ask.citation-label 9" })).not.toBeInTheDocument();

    const sources = within(screen.getByRole("region", { name: "ask.evidence-title" }));
    const firstCard = sources.getByRole("link", { name: /kyoto temples/ });
    expect(firstCard).toHaveAttribute("href", "/memos/abc");
    expect(firstCard).toHaveTextContent("[1]");
    expect(firstCard).toHaveTextContent("2025");
    expect(firstCard).toHaveTextContent("#travel");
    expect(within(firstCard).getByText("ask.evidence-cited")).toBeInTheDocument();
    expect(within(firstCard).getByText("ask.source-vector 1")).toBeInTheDocument();
    expect(within(firstCard).getByText("ask.source-keyword 2")).toBeInTheDocument();
    const secondCard = sources.getByRole("link", { name: /sourdough bread/ });
    expect(secondCard).toHaveAttribute("href", "/memos/def");
    expect(within(secondCard).queryByText("ask.evidence-cited")).not.toBeInTheDocument();
    expect(within(secondCard).queryByText(/ask.source-vector/)).not.toBeInTheDocument();
    expect(within(secondCard).getByText("ask.source-keyword 1")).toBeInTheDocument();
  });

  it("reports outcomes without an answer", () => {
    state.hook = {
      turns: [
        makeTurn({
          id: 1,
          question: "Nothing here",
          conclusion: { status: AskStatus.NO_RELEVANT_MEMOS, citedNumbers: [] } as unknown as AskConclusion,
        }),
        makeTurn({
          id: 2,
          question: "Unsupported",
          answer: "A guess without sources.",
          evidence: [makeEvidence({ number: 1 })],
          conclusion: { status: AskStatus.UNCITED_ANSWER, citedNumbers: [] } as unknown as AskConclusion,
        }),
        makeTurn({ id: 3, question: "Failed", error: "provider unavailable" }),
        makeTurn({ id: 4, question: "Interrupted", answer: "Partial", stopped: true }),
      ],
      pending: false,
      ask: vi.fn(),
      stop: vi.fn(),
    };
    renderAsk();

    expect(screen.getByText("ask.status-no-relevant-memos")).toBeInTheDocument();
    expect(screen.getByText("ask.status-uncited-answer")).toBeInTheDocument();
    expect(screen.getByRole("alert")).toHaveTextContent("provider unavailable");
    expect(screen.getByText("ask.stopped")).toBeInTheDocument();
  });
});
