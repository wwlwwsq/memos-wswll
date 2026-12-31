import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { beforeAll, beforeEach, describe, expect, it, vi } from "vitest";
import AskSidebarContent from "@/components/AppSidebar/AskSidebarContent";
import { AppSidebarProvider } from "@/contexts/AppSidebarContext";
import type { AskConversation, AskProject } from "@/lib/ask-history";

const state = vi.hoisted(() => ({
  hook: {
    loading: false,
    conversations: [] as AskConversation[],
    projects: [] as AskProject[],
    activeId: null as string | null,
    pending: false,
    refreshingProjects: [] as string[],
    newConversation: vi.fn(),
    selectConversation: vi.fn(),
    deleteConversation: vi.fn(),
    updateConversation: vi.fn(),
    createProject: vi.fn(),
    updateProject: vi.fn(),
    deleteProject: vi.fn(),
    refreshProjectMemory: vi.fn(),
  },
}));

vi.mock("@/hooks/useAskMemos", () => ({
  useAskMemos: () => state.hook,
}));

vi.mock("@/utils/i18n", () => ({
  useTranslate: () => (key: string) => key,
}));

vi.mock("@/lib/toast", () => ({
  showErrorToast: vi.fn(),
}));

// Base UI menus reach for layout/pointer APIs jsdom doesn't implement.
beforeAll(() => {
  Element.prototype.scrollIntoView = vi.fn();
  Element.prototype.hasPointerCapture = vi.fn(() => false);
  Element.prototype.setPointerCapture = vi.fn();
  Element.prototype.releasePointerCapture = vi.fn();
});

const makeConversation = (id: string, overrides: Partial<AskConversation> = {}): AskConversation => ({
  id,
  topic: "",
  project: "",
  createdAt: 1,
  updatedAt: 1,
  turns: [{ id: 1, question: `Question ${id}`, evidence: [], answer: "Answer", pending: false, stopped: false }],
  ...overrides,
});

const makeProject = (name: string, overrides: Partial<AskProject> = {}): AskProject => ({
  name,
  title: "Trip plan",
  memory: "- old note",
  createdAt: 1,
  updatedAt: 1,
  ...overrides,
});

const makeHook = (overrides: Partial<typeof state.hook> = {}): typeof state.hook => ({
  loading: false,
  conversations: [],
  projects: [],
  activeId: null,
  pending: false,
  refreshingProjects: [],
  newConversation: vi.fn(),
  selectConversation: vi.fn(),
  deleteConversation: vi.fn(async () => {}),
  updateConversation: vi.fn(async () => {}),
  createProject: vi.fn(async (input: { title: string; memory: string }) => makeProject("askProjects/new", input)),
  updateProject: vi.fn(async (name: string, changes: { title?: string; memory?: string }) =>
    makeProject(name, { title: changes.title ?? "Trip plan", memory: changes.memory ?? "" }),
  ),
  deleteProject: vi.fn(async () => {}),
  refreshProjectMemory: vi.fn(async () => {}),
  ...overrides,
});

const renderSidebar = () =>
  render(
    <MemoryRouter>
      <AppSidebarProvider>
        <AskSidebarContent />
      </AppSidebarProvider>
    </MemoryRouter>,
  );

describe("AskSidebarContent", () => {
  beforeEach(() => {
    state.hook = makeHook();
  });

  it("groups titled conversations by topic with projects above them", () => {
    state.hook = makeHook({
      projects: [makeProject("askProjects/p1")],
      conversations: [
        makeConversation("c1", {
          topic: "travel",
          updatedAt: 30,
          turns: [{ id: 1, question: "Kyoto trip", evidence: [], answer: "A", pending: false, stopped: false }],
        }),
        makeConversation("c2", {
          topic: "travel",
          updatedAt: 25,
          turns: [{ id: 1, question: "Kyoto food", evidence: [], answer: "A", pending: false, stopped: false }],
        }),
        makeConversation("c3", {
          topic: "work",
          updatedAt: 40,
          turns: [{ id: 1, question: "Standup notes", evidence: [], answer: "A", pending: false, stopped: false }],
        }),
        makeConversation("c4", {
          topic: "",
          updatedAt: 20,
          turns: [{ id: 1, question: "Unfiled question", evidence: [], answer: "A", pending: false, stopped: false }],
        }),
        makeConversation("c5", {
          topic: "work",
          updatedAt: 50,
          turns: [{ id: 1, question: "", evidence: [], answer: "", pending: false, stopped: false }],
        }),
      ],
      activeId: "c1",
    });
    renderSidebar();

    expect(screen.getByRole("navigation", { name: "ask.history-title" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "ask.new-conversation" })).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "ask.projects-title" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Trip plan" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "ask.project-new" })).toBeInTheDocument();

    expect(screen.getByRole("heading", { name: "travel" })).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "work" })).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "ask.topic-unassigned" })).toBeInTheDocument();
    expect(screen.getByText("Unfiled question")).toBeInTheDocument();
    expect(screen.getAllByRole("button", { name: "ask.conversation-actions" })).toHaveLength(4);

    const active = screen.getByRole("button", { name: "Kyoto trip" });
    expect(active).toHaveAttribute("aria-pressed", "true");
    expect(screen.getByRole("button", { name: "Kyoto food" })).not.toHaveAttribute("aria-pressed");

    fireEvent.click(screen.getByRole("button", { name: "Kyoto food" }));
    expect(state.hook.selectConversation).toHaveBeenCalledWith("c2");

    fireEvent.click(screen.getByRole("button", { name: "ask.new-conversation" }));
    expect(state.hook.newConversation).toHaveBeenCalledOnce();
  });

  it("hides conversation groups while loading", () => {
    state.hook = makeHook({
      loading: true,
      projects: [makeProject("askProjects/p1")],
      conversations: [makeConversation("c1", { topic: "travel" })],
    });
    renderSidebar();

    expect(screen.getByRole("heading", { name: "ask.projects-title" })).toBeInTheDocument();
    expect(screen.queryByRole("heading", { name: "travel" })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Question c1" })).not.toBeInTheDocument();
  });

  it("ignores conversation navigation while pending", () => {
    state.hook = makeHook({
      pending: true,
      conversations: [makeConversation("c1", { topic: "travel" })],
      activeId: "c1",
    });
    renderSidebar();

    fireEvent.click(screen.getByRole("button", { name: "Question c1" }));
    fireEvent.click(screen.getByRole("button", { name: "ask.new-conversation" }));

    expect(state.hook.selectConversation).not.toHaveBeenCalled();
    expect(state.hook.newConversation).not.toHaveBeenCalled();
  });

  it("creates and edits a project through the project dialog", async () => {
    state.hook = makeHook({
      projects: [makeProject("askProjects/p1")],
      refreshingProjects: ["askProjects/p1"],
    });
    renderSidebar();

    fireEvent.click(screen.getByRole("button", { name: "ask.project-new" }));
    let dialog = screen.getByRole("dialog");
    expect(within(dialog).getByText("ask.project-new")).toBeInTheDocument();

    fireEvent.change(within(dialog).getByLabelText("ask.project-title"), { target: { value: "  New trip  " } });
    fireEvent.change(within(dialog).getByLabelText("ask.project-memory"), { target: { value: "likes tea" } });
    fireEvent.click(within(dialog).getByRole("button", { name: "common.save" }));

    await waitFor(() => expect(state.hook.createProject).toHaveBeenCalledWith({ title: "New trip", memory: "likes tea" }));
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());

    fireEvent.click(screen.getByRole("button", { name: /Trip plan/ }));
    dialog = screen.getByRole("dialog");
    expect(within(dialog).getByText("ask.project-edit")).toBeInTheDocument();
    expect(within(dialog).getByRole("status")).toHaveTextContent("ask.project-memory-refreshing");
    expect(within(dialog).getByLabelText("ask.project-title")).toHaveValue("Trip plan");
    expect(within(dialog).getByLabelText("ask.project-memory")).toHaveValue("- old note");

    fireEvent.change(within(dialog).getByLabelText("ask.project-memory"), { target: { value: "manual memory" } });
    fireEvent.click(within(dialog).getByRole("button", { name: "common.save" }));

    await waitFor(() =>
      expect(state.hook.updateProject).toHaveBeenCalledWith("askProjects/p1", { title: "Trip plan", memory: "manual memory" }),
    );
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
  });

  it("opens conversation settings from the row menu and saves the chosen topic", async () => {
    state.hook = makeHook({
      projects: [makeProject("askProjects/p1")],
      conversations: [makeConversation("c1", { topic: "travel", project: "askProjects/p1" }), makeConversation("c2", { topic: "work" })],
    });
    renderSidebar();

    fireEvent.click(screen.getAllByRole("button", { name: "ask.conversation-actions" })[0]);
    fireEvent.click(await screen.findByRole("menuitem", { name: "ask.conversation-settings" }));

    const dialog = screen.getByRole("dialog");
    expect(within(dialog).getByText("ask.conversation-settings-title")).toBeInTheDocument();
    expect(within(dialog).getByLabelText("ask.topic-label")).toHaveValue("travel");

    fireEvent.click(within(dialog).getByRole("button", { name: "work" }));
    expect(within(dialog).getByLabelText("ask.topic-label")).toHaveValue("work");
    fireEvent.click(within(dialog).getByRole("button", { name: "common.save" }));

    await waitFor(() => expect(state.hook.updateConversation).toHaveBeenCalledWith("c1", { topic: "work", project: "askProjects/p1" }));
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
  });

  it("confirms deleting a conversation and a project from their row menus", async () => {
    state.hook = makeHook({
      projects: [makeProject("askProjects/p1")],
      conversations: [makeConversation("c1", { topic: "travel" })],
    });
    renderSidebar();

    fireEvent.click(screen.getByRole("button", { name: "ask.conversation-actions" }));
    fireEvent.click(await screen.findByRole("menuitem", { name: "ask.history-delete" }));
    let alert = screen.getByRole("alertdialog");
    expect(within(alert).getByText("ask.conversation-delete-confirm")).toBeInTheDocument();
    fireEvent.click(within(alert).getByRole("button", { name: "common.delete" }));
    await waitFor(() => expect(state.hook.deleteConversation).toHaveBeenCalledWith("c1"));
    await waitFor(() => expect(screen.queryByRole("alertdialog")).not.toBeInTheDocument());

    fireEvent.click(screen.getByRole("button", { name: "common.edit-name" }));
    fireEvent.click(await screen.findByRole("menuitem", { name: "common.delete" }));
    alert = screen.getByRole("alertdialog");
    expect(within(alert).getByText("ask.project-delete-confirm")).toBeInTheDocument();
    fireEvent.click(within(alert).getByRole("button", { name: "common.delete" }));
    await waitFor(() => expect(state.hook.deleteProject).toHaveBeenCalledWith("askProjects/p1"));
    await waitFor(() => expect(screen.queryByRole("alertdialog")).not.toBeInTheDocument());
  });
});
