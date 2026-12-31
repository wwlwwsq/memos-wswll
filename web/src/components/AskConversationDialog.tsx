import { Button, Dialog, Field, Input, Select } from "@usememos/ui";
import { type CSSProperties, useState } from "react";
import { type AskProject, useAskMemos } from "@/hooks/useAskMemos";
import { getErrorMessage } from "@/lib/error";
import { showErrorToast } from "@/lib/toast";
import { useTranslate } from "@/utils/i18n";

interface Props {
  conversationId: string;
  topic: string;
  project: string;
  topics: string[];
  projects: AskProject[];
  onClose: () => void;
}

const AskConversationDialog = ({ conversationId, topic: initialTopic, project: initialProject, topics, projects, onClose }: Props) => {
  const t = useTranslate();
  const { updateConversation } = useAskMemos();
  const [topic, setTopic] = useState(initialTopic);
  const [project, setProject] = useState(initialProject);
  const [saving, setSaving] = useState(false);
  const projectOptions = [
    { value: "", label: t("ask.project-none") },
    ...projects.map((item) => ({ value: item.name, label: item.title })),
  ];

  const save = async () => {
    if (saving) return;
    setSaving(true);
    try {
      await updateConversation(conversationId, { topic, project });
      onClose();
    } catch (error) {
      showErrorToast(getErrorMessage(error));
    } finally {
      setSaving(false);
    }
  };

  return (
    <Dialog.Root
      open
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
    >
      <Dialog.Popup closeLabel={t("common.close")} style={{ "--mu-dialog-width": "26rem" } as CSSProperties}>
        <div className="flex flex-col gap-4">
          <Dialog.Title>{t("ask.conversation-settings-title")}</Dialog.Title>
          <Field.Root>
            <Field.Label>{t("ask.topic-label")}</Field.Label>
            <Input value={topic} maxLength={128} disabled={saving} onChange={(event) => setTopic(event.target.value)} />
          </Field.Root>
          {topics.length > 0 && (
            <div className="flex flex-wrap gap-1">
              {topics.map((item) => (
                <Button key={item} type="button" size="xs" variant="neutral" disabled={saving} onClick={() => setTopic(item)}>
                  {item}
                </Button>
              ))}
            </div>
          )}
          <Field.Root>
            <Field.Label>{t("ask.project-label")}</Field.Label>
            <Select.Root
              items={projectOptions}
              value={project}
              disabled={saving}
              onValueChange={(value) => setProject(typeof value === "string" ? value : "")}
            >
              <Select.Trigger>
                <Select.Value />
              </Select.Trigger>
              <Select.Popup>
                {projectOptions.map((option) => (
                  <Select.Item key={option.value} value={option.value}>
                    {option.label}
                  </Select.Item>
                ))}
              </Select.Popup>
            </Select.Root>
          </Field.Root>
        </div>
        <Dialog.Footer>
          <Button variant="ghost" disabled={saving} onClick={onClose}>
            {t("common.cancel")}
          </Button>
          <Button variant="primary" loading={saving} onClick={() => void save()}>
            {t("common.save")}
          </Button>
        </Dialog.Footer>
      </Dialog.Popup>
    </Dialog.Root>
  );
};

export default AskConversationDialog;
