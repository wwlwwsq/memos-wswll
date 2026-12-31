import { create } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { act, renderHook, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { MemoryRouter } from "react-router-dom";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { type AskMemosContextValue, AskMemosProvider, type AskProject, useAskMemos } from "@/hooks/useAskMemos";
import { ASK_HISTORY_STORAGE_KEY } from "@/lib/ask-history";
import {
  type AskConversation as AskConversationProto,
  AskConversationSchema,
  type AskConversationTurn,
  AskConversationTurnSchema,
  type AskProject as AskProjectProto,
  AskProjectSchema,
  AskStatus,
} from "@/types/proto/api/ask_service_pb";

const mocks = vi.hoisted(() => ({
  askMemos: vi.fn(),
  listAskConversations: vi.fn(),
  listAskProjects: vi.fn(),
  createAskConversation: vi.fn(),
  appendAskConversationTurn: vi.fn(),
  updateAskConversation: vi.fn(),
  deleteAskConversation: vi.fn(),
  createAskProject: vi.fn(),
  updateAskProject: vi.fn(),
  deleteAskProject: vi.fn(),
  refreshAskProjectMemory: vi.fn(),
  showErrorToast: vi.fn(),
}));

vi.mock("@/connect", () => ({
  askServiceClient: {
    askMemos: mocks.askMemos,
    listAskConversations: mocks.listAskConversations,
    listAskProjects: mocks.listAskProjects,
    createAskConversation: mocks.createAskConversation,
    appendAskConversationTurn: mocks.appendAskConversationTurn,
    updateAskConversation: mocks.updateAskConversation,
    deleteAskConversation: mocks.deleteAskConversation,
    createAskProject: mocks.createAskProject,
    updateAskProject: mocks.updateAskProject,
    deleteAskProject: mocks.deleteAskProject,
    refreshAskProjectMemory: mocks.refreshAskProjectMemory,
  },
}));

vi.mock("@/lib/toast", () => ({
  showErrorToast: mocks.showErrorToast,
}));

vi.mock("@/hooks/useCurrentUser", () => ({
  default: () => ({ name: "users/alice" }),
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

const answered = (text: string) => {
  return (async function* () {
    yield { event: { case: "textDelta", value: text } };
    yield { event: { case: "conclusion", value: { status: AskStatus.ANSWERED, citedNumbers: [1] } } };
  })();
};

const timestamp = (day: number, hour = 0) => timestampFromDate(new Date(Date.UTC(2026, 0, day, hour, 0, 0)));

const makeServerTurn = (overrides: { question?: string; answer?: string; error?: string; stopped?: boolean } = {}): AskConversationTurn =>
  create(AskConversationTurnSchema, {
    question: "Where did I go?",
    answer: "Kyoto [1].",
    ...overrides,
  });

const makeServerConversation = (
  uid: string,
  overrides: {
    topic?: string;
    project?: string;
    turns?: AskConversationTurn[];
    createTime?: AskConversationProto["createTime"];
    updateTime?: AskConversationProto["updateTime"];
  } = {},
): AskConversationProto =>
  create(AskConversationSchema, {
    name: `askConversations/${uid}`,
    topic: "",
    project: "",
    turns: [makeServerTurn()],
    createTime: timestamp(1),
    updateTime: timestamp(2),
    ...overrides,
  });

const makeServerProject = (
  name: string,
  overrides: {
    title?: string;
    memory?: string;
    createTime?: AskProjectProto["createTime"];
    updateTime?: AskProjectProto["updateTime"];
  } = {},
): AskProjectProto =>
  create(AskProjectSchema, {
    name,
    title: "Trip",
    memory: "- likes coffee",
    createTime: timestamp(1),
    updateTime: timestamp(2),
    ...overrides,
  });

const cloneConversation = (
  current: AskConversationProto,
  changes: { topic?: string; project?: string; turns?: AskConversationTurn[]; updateTime?: AskConversationProto["updateTime"] },
): AskConversationProto =>
  create(AskConversationSchema, {
    name: current.name,
    topic: changes.topic ?? current.topic,
    project: changes.project ?? current.project,
    turns: changes.turns ?? current.turns,
    createTime: current.createTime,
    updateTime: changes.updateTime ?? current.updateTime,
  });

const cloneProject = (
  current: AskProjectProto,
  changes: { title?: string; memory?: string; updateTime?: AskProjectProto["updateTime"] },
): AskProjectProto =>
  create(AskProjectSchema, {
    name: current.name,
    title: changes.title ?? current.title,
    memory: changes.memory ?? current.memory,
    createTime: current.createTime,
    updateTime: changes.updateTime ?? current.updateTime,
  });

let conversationSeq = 0;
let projectSeq = 0;
let serverConversations: AskConversationProto[] = [];
let serverProjects: AskProjectProto[] = [];

const wrapper = ({ children }: { children: ReactNode }) => (
  <MemoryRouter initialEntries={["/ask"]}>
    <AskMemosProvider>{children}</AskMemosProvider>
  </MemoryRouter>
);

const renderAsk = () => renderHook(() => useAskMemos(), { wrapper });

const waitForLoad = async (result: { current: AskMemosContextValue }) => {
  await waitFor(() => {
    expect(mocks.listAskConversations).toHaveBeenCalledWith({});
    expect(mocks.listAskProjects).toHaveBeenCalledWith({});
    expect(result.current.loading).toBe(false);
  });
};

const saveLegacyConversation = () => {
  window.localStorage.setItem(
    ASK_HISTORY_STORAGE_KEY,
    JSON.stringify({
      activeId: "legacy-1",
      conversations: [
        {
          id: "legacy-1",
          createdAt: 100,
          updatedAt: 200,
          turns: [{ id: 1, question: "old question", answer: "old answer", evidence: [], stopped: false }],
        },
      ],
    }),
  );
};

describe("AskMemosProvider", () => {
  beforeEach(() => {
    for (const mock of Object.values(mocks)) {
      mock.mockReset();
    }
    conversationSeq = 0;
    projectSeq = 0;
    serverConversations = [];
    serverProjects = [];
    window.localStorage.clear();

    mocks.listAskConversations.mockImplementation(async () => ({ askConversations: serverConversations }));
    mocks.listAskProjects.mockImplementation(async () => ({ askProjects: serverProjects }));
    mocks.createAskConversation.mockImplementation(
      async (request: { askConversation?: { topic?: string; project?: string; turns?: AskConversationTurn[] } }) => {
        const created = makeServerConversation(`conv-${++conversationSeq}`, {
          topic: request.askConversation?.topic ?? "",
          project: request.askConversation?.project ?? "",
          turns: request.askConversation?.turns ?? [],
          createTime: timestamp(10, conversationSeq),
          updateTime: timestamp(10, conversationSeq),
        });
        serverConversations = [created, ...serverConversations];
        return created;
      },
    );
    mocks.appendAskConversationTurn.mockImplementation(async (request: { parent: string; turn?: AskConversationTurn }) => {
      const current = serverConversations.find((item) => item.name === request.parent);
      if (!current) throw new Error("conversation not found");
      const updated = cloneConversation(current, {
        turns: [...current.turns, ...(request.turn ? [request.turn] : [])],
        updateTime: timestamp(11),
      });
      serverConversations = serverConversations.map((item) => (item.name === current.name ? updated : item));
      return updated;
    });
    mocks.updateAskConversation.mockImplementation(
      async (request: { askConversation?: { name: string; topic?: string; project?: string }; updateMask?: { paths: string[] } }) => {
        const input = request.askConversation;
        const current = serverConversations.find((item) => item.name === input?.name);
        if (!input || !current) throw new Error("conversation not found");
        const paths = request.updateMask?.paths ?? [];
        const updated = cloneConversation(current, {
          topic: paths.includes("topic") ? input.topic : undefined,
          project: paths.includes("project") ? input.project : undefined,
          updateTime: timestamp(12),
        });
        serverConversations = serverConversations.map((item) => (item.name === current.name ? updated : item));
        return updated;
      },
    );
    mocks.deleteAskConversation.mockImplementation(async (request: { name: string }) => {
      serverConversations = serverConversations.filter((item) => item.name !== request.name);
      return {};
    });
    mocks.createAskProject.mockImplementation(async (request: { askProject?: { title?: string; memory?: string } }) => {
      const created = makeServerProject(`askProjects/proj-${++projectSeq}`, {
        title: request.askProject?.title ?? "",
        memory: request.askProject?.memory ?? "",
        createTime: timestamp(10),
        updateTime: timestamp(10),
      });
      serverProjects = [created, ...serverProjects];
      return created;
    });
    mocks.updateAskProject.mockImplementation(
      async (request: { askProject?: { name: string; title?: string; memory?: string }; updateMask?: { paths: string[] } }) => {
        const input = request.askProject;
        const current = serverProjects.find((item) => item.name === input?.name);
        if (!input || !current) throw new Error("project not found");
        const paths = request.updateMask?.paths ?? [];
        const updated = cloneProject(current, {
          title: paths.includes("title") ? input.title : undefined,
          memory: paths.includes("memory") ? input.memory : undefined,
          updateTime: timestamp(12),
        });
        serverProjects = serverProjects.map((item) => (item.name === current.name ? updated : item));
        return updated;
      },
    );
    mocks.deleteAskProject.mockImplementation(async (request: { name: string }) => {
      serverProjects = serverProjects.filter((item) => item.name !== request.name);
      serverConversations = serverConversations.map((item) =>
        item.project === request.name ? cloneConversation(item, { project: "", updateTime: timestamp(12) }) : item,
      );
      return {};
    });
    mocks.refreshAskProjectMemory.mockImplementation(async (request: { name: string }) => {
      const current = serverProjects.find((item) => item.name === request.name);
      if (!current) throw new Error("project not found");
      const updated = cloneProject(current, {
        memory: `${current.memory}${current.memory ? "\n" : ""}- distilled`,
        updateTime: timestamp(13),
      });
      serverProjects = serverProjects.map((item) => (item.name === current.name ? updated : item));
      return updated;
    });
  });

  it("collects evidence, text deltas and conclusion into one turn and saves it", async () => {
    async function* stream() {
      yield { event: { case: "evidence", value: { items: [evidence] } } };
      yield { event: { case: "textDelta", value: "Kyoto " } };
      yield { event: { case: "textDelta", value: "temples [1]." } };
      yield { event: { case: "conclusion", value: { status: AskStatus.ANSWERED, citedNumbers: [1] } } };
    }
    mocks.askMemos.mockReturnValue(stream());
    const { result } = renderAsk();
    await waitForLoad(result);

    await act(async () => {
      await result.current.ask("  kyoto temples  ");
    });

    expect(mocks.askMemos).toHaveBeenCalledWith({ query: "kyoto temples", history: [] }, { signal: expect.any(AbortSignal) });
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

    expect(mocks.createAskConversation).toHaveBeenCalledOnce();
    const saved = mocks.createAskConversation.mock.calls[0][0].askConversation;
    expect(saved.turns).toHaveLength(1);
    expect(saved.turns[0]).toMatchObject({ question: "kyoto temples", answer: "Kyoto temples [1].", stopped: false });
    expect(saved.turns[0].conclusion?.status).toBe(AskStatus.ANSWERED);
    expect(result.current.activeId).toBe("conv-1");
    expect(result.current.conversations.map((conversation) => conversation.id)).toEqual(["conv-1"]);
  });

  it("ignores a blank question", async () => {
    const { result } = renderAsk();
    await waitForLoad(result);

    await act(async () => {
      await result.current.ask("   ");
    });

    expect(mocks.askMemos).not.toHaveBeenCalled();
    expect(result.current.conversations).toEqual([]);
    expect(result.current.turns).toEqual([]);
  });

  it("keeps the partial answer, reports the failure and saves the failed turn", async () => {
    async function* failing() {
      yield { event: { case: "textDelta", value: "Partial" } };
      throw new Error("provider unavailable");
    }
    mocks.askMemos.mockReturnValue(failing());
    const { result } = renderAsk();
    await waitForLoad(result);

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
    const saved = mocks.createAskConversation.mock.calls[0][0].askConversation;
    expect(saved.turns[0]).toMatchObject({ question: "kyoto", answer: "Partial", error: "provider unavailable", stopped: false });
  });

  it("stops an answer in flight, ignores another question until it stops and saves it as stopped", async () => {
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
    const { result } = renderAsk();
    await waitForLoad(result);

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
    const saved = mocks.createAskConversation.mock.calls[0][0].askConversation;
    expect(saved.turns[0]).toMatchObject({ question: "kyoto", answer: "Partial", stopped: true });
  });

  it("sends completed turns as history and appends later turns to the saved conversation", async () => {
    mocks.askMemos.mockReturnValueOnce(answered("Kyoto [1].")).mockReturnValueOnce(answered("More [1]."));
    const { result } = renderAsk();
    await waitForLoad(result);

    await act(async () => {
      await result.current.ask("where");
    });
    await act(async () => {
      await result.current.ask("more");
    });

    expect(mocks.askMemos).toHaveBeenNthCalledWith(1, { query: "where", history: [] }, { signal: expect.any(AbortSignal) });
    expect(mocks.askMemos).toHaveBeenNthCalledWith(
      2,
      { query: "more", history: [{ question: "where", answer: "Kyoto [1]." }] },
      { signal: expect.any(AbortSignal) },
    );
    expect(mocks.createAskConversation).toHaveBeenCalledOnce();
    expect(mocks.appendAskConversationTurn).toHaveBeenCalledOnce();
    const appendRequest = mocks.appendAskConversationTurn.mock.calls[0][0];
    expect(appendRequest.parent).toBe("askConversations/conv-1");
    expect(appendRequest.turn).toMatchObject({ question: "more", answer: "More [1].", stopped: false });
    expect(result.current.activeId).toBe("conv-1");
    expect(result.current.conversations).toHaveLength(1);
    expect(result.current.turns.map((turn) => turn.question)).toEqual(["where", "more"]);
  });

  it("leaves a failed turn out of the history", async () => {
    async function* failing() {
      yield { event: { case: "textDelta", value: "Partial" } };
      throw new Error("provider unavailable");
    }
    mocks.askMemos.mockReturnValueOnce(failing()).mockReturnValueOnce(answered("Done [1]."));
    const { result } = renderAsk();
    await waitForLoad(result);

    await act(async () => {
      await result.current.ask("first");
    });
    await act(async () => {
      await result.current.ask("second");
    });

    expect(mocks.askMemos).toHaveBeenNthCalledWith(2, { query: "second", history: [] }, { signal: expect.any(AbortSignal) });
    expect(mocks.appendAskConversationTurn).toHaveBeenCalledOnce();
  });

  it("loads saved conversations and projects, then switches, starts and deletes conversations", async () => {
    serverProjects = [makeServerProject("askProjects/p1", { title: "Trip" })];
    serverConversations = [
      makeServerConversation("saved-new", {
        topic: "travel",
        turns: [makeServerTurn({ question: "New question" })],
        updateTime: timestamp(5),
      }),
      makeServerConversation("saved-old", {
        topic: "travel",
        turns: [makeServerTurn({ question: "Old question" })],
        updateTime: timestamp(4),
      }),
    ];
    mocks.askMemos.mockReturnValue(answered("Other answer [1]."));
    const { result } = renderAsk();
    await waitForLoad(result);

    expect(result.current.activeId).toBe("saved-new");
    expect(result.current.turns[0].question).toBe("New question");
    expect(result.current.projects).toHaveLength(1);
    expect(result.current.projects[0]).toMatchObject({ name: "askProjects/p1", title: "Trip" });

    act(() => {
      result.current.selectConversation("saved-old");
    });
    expect(result.current.turns[0].question).toBe("Old question");

    act(() => {
      result.current.newConversation();
    });
    expect(result.current.activeId).toBeNull();
    expect(result.current.turns).toEqual([]);

    await act(async () => {
      await result.current.ask("other");
    });
    expect(result.current.activeId).toBe("conv-1");
    expect(result.current.conversations).toHaveLength(3);
    expect(result.current.turns[0].question).toBe("other");

    act(() => {
      result.current.selectConversation("saved-old");
    });
    await act(async () => {
      await result.current.deleteConversation("saved-old");
    });
    expect(mocks.deleteAskConversation).toHaveBeenCalledWith({ name: "askConversations/saved-old" });
    expect(result.current.conversations.map((conversation) => conversation.id)).not.toContain("saved-old");
    expect(result.current.activeId).toBe("conv-1");
    expect(result.current.turns[0].question).toBe("other");

    await act(async () => {
      await result.current.deleteConversation("conv-1");
    });
    expect(result.current.activeId).toBe("saved-new");

    await act(async () => {
      await result.current.deleteConversation("saved-new");
    });
    expect(mocks.deleteAskConversation).toHaveBeenCalledWith({ name: "askConversations/saved-new" });
    expect(result.current.conversations).toEqual([]);
    expect(result.current.activeId).toBeNull();
    expect(result.current.turns).toEqual([]);
  });

  it("sends the project with the question and refreshes the shared memory after saving", async () => {
    serverProjects = [makeServerProject("askProjects/p1", { memory: "- likes coffee" })];
    serverConversations = [
      makeServerConversation("saved", {
        topic: "travel",
        project: "askProjects/p1",
        turns: [makeServerTurn({ question: "Where", answer: "Kyoto [1]." })],
        updateTime: timestamp(5),
      }),
    ];
    mocks.askMemos.mockReturnValue(answered("More [1]."));
    const { result } = renderAsk();
    await waitForLoad(result);

    await act(async () => {
      await result.current.ask("next");
    });

    expect(mocks.askMemos).toHaveBeenCalledWith(
      { query: "next", history: [{ question: "Where", answer: "Kyoto [1]." }], project: "askProjects/p1" },
      { signal: expect.any(AbortSignal) },
    );
    await waitFor(() => expect(mocks.refreshAskProjectMemory).toHaveBeenCalledWith({ name: "askProjects/p1" }));
    await waitFor(() => expect(result.current.projects[0].memory).toContain("- distilled"));
    expect(result.current.projects[0].memory.startsWith("- likes coffee")).toBe(true);
  });

  it("keeps the current memory and clears the spinner when distillation fails", async () => {
    serverProjects = [makeServerProject("askProjects/p1", { memory: "- old" })];
    const { result } = renderAsk();
    await waitForLoad(result);
    mocks.refreshAskProjectMemory.mockRejectedValueOnce(new Error("provider down"));

    await act(async () => {
      await result.current.refreshProjectMemory("askProjects/p1");
    });

    expect(result.current.projects[0].memory).toBe("- old");
    expect(result.current.refreshingProjects).toEqual([]);
  });

  it("updates a conversation's topic and project and distills the assigned project", async () => {
    serverProjects = [makeServerProject("askProjects/p1", { title: "Trip" })];
    serverConversations = [
      makeServerConversation("saved", {
        topic: "old",
        turns: [makeServerTurn({ question: "Where", answer: "Kyoto [1]." })],
        updateTime: timestamp(5),
      }),
    ];
    const { result } = renderAsk();
    await waitForLoad(result);

    await act(async () => {
      await result.current.updateConversation("saved", { topic: "  travel  ", project: "askProjects/p1" });
    });

    expect(mocks.updateAskConversation).toHaveBeenCalledOnce();
    const request = mocks.updateAskConversation.mock.calls[0][0];
    expect(request.askConversation).toMatchObject({ name: "askConversations/saved", topic: "travel", project: "askProjects/p1" });
    expect(request.updateMask.paths).toEqual(["topic", "project"]);
    expect(result.current.conversations[0]).toMatchObject({ id: "saved", topic: "travel", project: "askProjects/p1" });
    await waitFor(() => expect(mocks.refreshAskProjectMemory).toHaveBeenCalledWith({ name: "askProjects/p1" }));
  });

  it("reports a save failure, keeps the unsaved conversation local and skips server calls for it", async () => {
    mocks.askMemos.mockReturnValue(answered("Done [1]."));
    mocks.createAskConversation.mockRejectedValueOnce(new Error("save failed"));
    const { result } = renderAsk();
    await waitForLoad(result);

    await act(async () => {
      await result.current.ask("hello");
    });

    expect(mocks.showErrorToast).toHaveBeenCalledWith("save failed");
    const localId = result.current.activeId;
    expect(localId?.startsWith("local:")).toBe(true);
    expect(result.current.conversations).toHaveLength(1);
    expect(result.current.turns[0]).toMatchObject({ question: "hello", answer: "Done [1].", pending: false });
    expect(result.current.pending).toBe(false);

    await act(async () => {
      await result.current.updateConversation(localId!, { topic: "topic" });
    });
    expect(mocks.updateAskConversation).not.toHaveBeenCalled();
    expect(result.current.conversations[0]).toMatchObject({ id: localId, topic: "topic" });

    await act(async () => {
      await result.current.deleteConversation(localId!);
    });
    expect(mocks.deleteAskConversation).not.toHaveBeenCalled();
    expect(result.current.conversations).toEqual([]);
    expect(result.current.activeId).toBeNull();
    expect(result.current.turns).toEqual([]);
  });

  it("creates, renames and deletes projects and detaches their conversations", async () => {
    serverProjects = [makeServerProject("askProjects/p1", { title: "Trip", memory: "- old" })];
    serverConversations = [makeServerConversation("saved", { project: "askProjects/p1", updateTime: timestamp(5) })];
    const { result } = renderAsk();
    await waitForLoad(result);

    let created: AskProject | undefined;
    await act(async () => {
      created = await result.current.createProject({ title: " New ", memory: " - note " });
    });
    expect(created).toMatchObject({ name: "askProjects/proj-1", title: "New", memory: "- note" });
    const createRequest = mocks.createAskProject.mock.calls[0][0];
    expect(createRequest.askProject).toMatchObject({ title: "New", memory: "- note" });
    expect(result.current.projects.map((project) => project.name)).toEqual(["askProjects/proj-1", "askProjects/p1"]);

    await act(async () => {
      await result.current.updateProject("askProjects/proj-1", { title: "  Renamed  " });
    });
    const updateRequest = mocks.updateAskProject.mock.calls[0][0];
    expect(updateRequest.askProject).toMatchObject({ name: "askProjects/proj-1", title: "Renamed", memory: "- note" });
    expect(updateRequest.updateMask.paths).toEqual(["title"]);
    expect(result.current.projects.find((project) => project.name === "askProjects/proj-1")?.title).toBe("Renamed");

    await act(async () => {
      await result.current.deleteProject("askProjects/p1");
    });
    expect(mocks.deleteAskProject).toHaveBeenCalledWith({ name: "askProjects/p1" });
    expect(result.current.projects.map((project) => project.name)).toEqual(["askProjects/proj-1"]);
    expect(result.current.conversations.find((conversation) => conversation.id === "saved")?.project).toBe("");
  });

  it("lands a manual memory edit after a distillation already in flight", async () => {
    serverProjects = [makeServerProject("askProjects/p1", { title: "Trip", memory: "- old" })];
    const { result } = renderAsk();
    await waitForLoad(result);

    let resolveRefresh!: (project: AskProjectProto) => void;
    mocks.refreshAskProjectMemory.mockReturnValueOnce(
      new Promise<AskProjectProto>((resolve) => {
        resolveRefresh = resolve;
      }),
    );

    let refreshRun: Promise<void> | undefined;
    act(() => {
      refreshRun = result.current.refreshProjectMemory("askProjects/p1");
    });
    await waitFor(() => expect(result.current.refreshingProjects).toContain("askProjects/p1"));

    let updateRun: Promise<AskProject> | undefined;
    act(() => {
      updateRun = result.current.updateProject("askProjects/p1", { memory: "manual note" });
    });
    expect(mocks.updateAskProject).not.toHaveBeenCalled();

    await act(async () => {
      resolveRefresh(makeServerProject("askProjects/p1", { title: "Trip", memory: "auto note" }));
      await refreshRun;
      await updateRun;
    });

    expect(mocks.updateAskProject).toHaveBeenCalledOnce();
    const request = mocks.updateAskProject.mock.calls[0][0];
    expect(request.askProject).toMatchObject({ name: "askProjects/p1", title: "Trip", memory: "manual note" });
    expect(request.updateMask.paths).toEqual(["memory"]);
    expect(result.current.projects[0].memory).toBe("manual note");
    expect(result.current.refreshingProjects).toEqual([]);
  });

  it("uploads legacy browser conversations once when the server has none", async () => {
    saveLegacyConversation();
    const { result } = renderAsk();

    await waitFor(() => expect(result.current.conversations).toHaveLength(1));
    await waitFor(() => expect(result.current.loading).toBe(false));

    expect(mocks.createAskConversation).toHaveBeenCalledOnce();
    const request = mocks.createAskConversation.mock.calls[0][0];
    expect(request.askConversation.turns[0]).toMatchObject({ question: "old question", answer: "old answer", stopped: false });
    expect(request.askConversation.topic).toBe("");
    expect(request.askConversation.project).toBe("");
    expect(result.current.activeId).toBe("conv-1");
    expect(result.current.turns[0]).toMatchObject({ question: "old question", answer: "old answer", pending: false });
    expect(window.localStorage.getItem(ASK_HISTORY_STORAGE_KEY)).toBeNull();
  });

  it("leaves the legacy browser copy alone when the server already has conversations", async () => {
    serverConversations = [makeServerConversation("saved", { turns: [makeServerTurn({ question: "Server question" })] })];
    saveLegacyConversation();
    const { result } = renderAsk();
    await waitForLoad(result);

    expect(result.current.conversations.map((conversation) => conversation.id)).toEqual(["saved"]);
    expect(mocks.createAskConversation).not.toHaveBeenCalled();
    expect(window.localStorage.getItem(ASK_HISTORY_STORAGE_KEY)).not.toBeNull();
  });

  it("keeps legacy browser history when an upload fails", async () => {
    saveLegacyConversation();
    mocks.createAskConversation.mockRejectedValueOnce(new Error("offline"));
    const { result } = renderAsk();

    await waitFor(() => expect(mocks.createAskConversation).toHaveBeenCalledOnce());
    await waitFor(() => expect(result.current.loading).toBe(false));

    expect(result.current.conversations).toEqual([]);
    expect(window.localStorage.getItem(ASK_HISTORY_STORAGE_KEY)).not.toBeNull();
  });
});
