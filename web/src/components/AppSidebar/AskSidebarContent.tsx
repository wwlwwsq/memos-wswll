import { Button, Menu, Spinner, Tooltip } from "@usememos/ui";
import { FolderIcon, MessageSquareIcon, MoreHorizontalIcon, PlusIcon } from "lucide-react";
import { useState } from "react";
import AskConversationDialog from "@/components/AskConversationDialog";
import AskProjectDialog from "@/components/AskProjectDialog";
import ConfirmDialog from "@/components/ConfirmDialog";
import { useAppSidebar } from "@/contexts/AppSidebarContext";
import { type AskConversation, type AskProject, useAskMemos } from "@/hooks/useAskMemos";
import { sortAskConversations } from "@/lib/ask-history";
import { handleError } from "@/lib/error";
import { showErrorToast } from "@/lib/toast";
import { cn } from "@/lib/utils";
import { useTranslate } from "@/utils/i18n";
import SidebarRow, {
  SIDEBAR_ROW_BOX_CLASSES,
  SIDEBAR_ROW_ICON_CLASSES,
  SIDEBAR_ROW_LABEL_CLASSES,
  SIDEBAR_ROW_SLOT_BUTTON_CLASSES,
  SIDEBAR_ROW_SLOT_CLASSES,
  sidebarRowStateAttributes,
  sidebarRowStateClasses,
} from "./SidebarRow";
import SidebarSection, { SIDEBAR_SECTION_STACK_CLASSES } from "./SidebarSection";

const ASK_MENU_TRIGGER_CLASSES = cn(
  SIDEBAR_ROW_SLOT_BUTTON_CLASSES,
  "text-mu-text-secondary transition-opacity md:opacity-0 md:group-hover/ask-row:opacity-100 md:focus-visible:opacity-100 data-popup-open:opacity-100",
);

const conversationTitle = (conversation: AskConversation): string => conversation.turns[0]?.question.trim() ?? "";

const AskSidebarContent = () => {
  const t = useTranslate();
  const { setMobileOpen } = useAppSidebar();
  const {
    loading,
    conversations,
    projects,
    activeId,
    pending,
    refreshingProjects,
    newConversation,
    selectConversation,
    deleteConversation,
    deleteProject,
  } = useAskMemos();
  const [conversationDialog, setConversationDialog] = useState<{ id: string; topic: string; project: string }>();
  const [projectDialog, setProjectDialog] = useState<{ project?: AskProject }>();
  const [deleteConversationTarget, setDeleteConversationTarget] = useState<AskConversation>();
  const [deleteProjectTarget, setDeleteProjectTarget] = useState<AskProject>();

  const titledConversations = conversations.filter((conversation) => conversationTitle(conversation) !== "");
  const topics = [...new Set(titledConversations.map((conversation) => conversation.topic.trim()).filter(Boolean))].sort();
  const groupsByTopic = new Map<string, AskConversation[]>();
  for (const conversation of sortAskConversations(titledConversations)) {
    const topic = conversation.topic.trim();
    const group = groupsByTopic.get(topic) ?? [];
    group.push(conversation);
    groupsByTopic.set(topic, group);
  }
  const topicGroups = [...groupsByTopic.entries()]
    .map(([topic, items]) => ({ topic, conversations: items }))
    .sort((a, b) => (b.conversations[0]?.updatedAt ?? 0) - (a.conversations[0]?.updatedAt ?? 0));

  const closeMobile = () => setMobileOpen(false);
  const startNewConversation = () => {
    if (pending) return;
    newConversation();
    closeMobile();
  };

  return (
    <>
      <nav className={SIDEBAR_SECTION_STACK_CLASSES} aria-label={t("ask.history-title")}>
        <div className="flex flex-col gap-0.5">
          <SidebarRow icon={PlusIcon} label={t("ask.new-conversation")} onClick={startNewConversation} />
        </div>
        <SidebarSection
          label={t("ask.projects-title")}
          action={
            <Tooltip.Root>
              <Tooltip.Trigger
                render={
                  <Button
                    variant="ghost"
                    size="xs"
                    onClick={() => setProjectDialog({})}
                    aria-label={t("ask.project-new")}
                    icon={<PlusIcon />}
                  />
                }
              />
              <Tooltip.Popup>{t("ask.project-new")}</Tooltip.Popup>
            </Tooltip.Root>
          }
        >
          {projects.length === 0 && <SidebarRow icon={PlusIcon} label={t("ask.project-new")} onClick={() => setProjectDialog({})} />}
          {projects.map((project) => (
            <div
              key={project.name}
              {...sidebarRowStateAttributes("idle")}
              className={cn(SIDEBAR_ROW_BOX_CLASSES, "group/ask-row pe-1", sidebarRowStateClasses("idle"))}
            >
              <button type="button" className={SIDEBAR_ROW_LABEL_CLASSES} onClick={() => setProjectDialog({ project })}>
                <span className={SIDEBAR_ROW_SLOT_CLASSES} aria-hidden="true">
                  <FolderIcon className={SIDEBAR_ROW_ICON_CLASSES} />
                </span>
                <span className="min-w-0 flex-1 truncate">{project.title}</span>
                {refreshingProjects.includes(project.name) && <Spinner size="sm" aria-label={t("ask.project-memory-refreshing")} />}
              </button>
              <Menu.Root modal={false}>
                <Menu.Trigger
                  nativeButton={false}
                  render={
                    <span
                      role="button"
                      tabIndex={0}
                      aria-label={t("common.edit-name", { name: project.title })}
                      className={ASK_MENU_TRIGGER_CLASSES}
                    />
                  }
                >
                  <MoreHorizontalIcon className="mu-icon-sm" />
                </Menu.Trigger>
                <Menu.Popup align="end">
                  <Menu.Item onClick={() => setProjectDialog({ project })}>{t("common.edit")}</Menu.Item>
                  <Menu.Item onClick={() => setDeleteProjectTarget(project)} danger>
                    {t("common.delete")}
                  </Menu.Item>
                </Menu.Popup>
              </Menu.Root>
            </div>
          ))}
        </SidebarSection>
        {!loading &&
          topicGroups.map((group) => (
            <SidebarSection key={group.topic || "untagged"} label={group.topic || t("ask.topic-unassigned")}>
              {group.conversations.map((conversation) => {
                const title = conversationTitle(conversation);
                const active = conversation.id === activeId;
                const state = active ? "current" : "idle";
                return (
                  <div
                    key={conversation.id}
                    {...sidebarRowStateAttributes(state)}
                    className={cn(SIDEBAR_ROW_BOX_CLASSES, "group/ask-row pe-1", sidebarRowStateClasses(state))}
                  >
                    <button
                      type="button"
                      aria-pressed={active || undefined}
                      className={SIDEBAR_ROW_LABEL_CLASSES}
                      onClick={() => {
                        if (pending) return;
                        selectConversation(conversation.id);
                        closeMobile();
                      }}
                    >
                      <span className={SIDEBAR_ROW_SLOT_CLASSES} aria-hidden="true">
                        <MessageSquareIcon className={SIDEBAR_ROW_ICON_CLASSES} />
                      </span>
                      <span className="min-w-0 flex-1 truncate">{title}</span>
                    </button>
                    <Menu.Root modal={false}>
                      <Menu.Trigger
                        nativeButton={false}
                        render={
                          <span
                            role="button"
                            tabIndex={0}
                            aria-label={t("ask.conversation-actions", { question: title })}
                            className={ASK_MENU_TRIGGER_CLASSES}
                          />
                        }
                      >
                        <MoreHorizontalIcon className="mu-icon-sm" />
                      </Menu.Trigger>
                      <Menu.Popup align="end">
                        <Menu.Item
                          disabled={pending}
                          onClick={() =>
                            setConversationDialog({ id: conversation.id, topic: conversation.topic, project: conversation.project })
                          }
                        >
                          {t("ask.conversation-settings")}
                        </Menu.Item>
                        <Menu.Item disabled={pending} onClick={() => setDeleteConversationTarget(conversation)} danger>
                          {t("ask.history-delete")}
                        </Menu.Item>
                      </Menu.Popup>
                    </Menu.Root>
                  </div>
                );
              })}
            </SidebarSection>
          ))}
      </nav>
      {conversationDialog && (
        <AskConversationDialog
          conversationId={conversationDialog.id}
          topic={conversationDialog.topic}
          project={conversationDialog.project}
          topics={topics}
          projects={projects}
          onClose={() => setConversationDialog(undefined)}
        />
      )}
      {projectDialog && (
        <AskProjectDialog
          project={projectDialog.project}
          refreshing={Boolean(projectDialog.project && refreshingProjects.includes(projectDialog.project.name))}
          onClose={() => setProjectDialog(undefined)}
        />
      )}
      <ConfirmDialog
        open={Boolean(deleteConversationTarget)}
        onOpenChange={(open) => {
          if (!open) setDeleteConversationTarget(undefined);
        }}
        title={t("ask.conversation-delete-confirm")}
        confirmLabel={t("common.delete")}
        cancelLabel={t("common.cancel")}
        confirmVariant="danger"
        onConfirm={async () => {
          if (!deleteConversationTarget) return;
          try {
            await deleteConversation(deleteConversationTarget.id);
          } catch (error) {
            handleError(error, showErrorToast, { context: "Delete Ask conversation" });
          } finally {
            setDeleteConversationTarget(undefined);
          }
        }}
      />
      <ConfirmDialog
        open={Boolean(deleteProjectTarget)}
        onOpenChange={(open) => {
          if (!open) setDeleteProjectTarget(undefined);
        }}
        title={t("ask.project-delete-confirm", { title: deleteProjectTarget?.title ?? "" })}
        confirmLabel={t("common.delete")}
        cancelLabel={t("common.cancel")}
        confirmVariant="danger"
        onConfirm={async () => {
          if (!deleteProjectTarget) return;
          try {
            await deleteProject(deleteProjectTarget.name);
          } catch (error) {
            handleError(error, showErrorToast, { context: "Delete Ask project" });
          } finally {
            setDeleteProjectTarget(undefined);
          }
        }}
      />
    </>
  );
};

export default AskSidebarContent;
