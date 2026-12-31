import { Button, Dialog, Field, Input, Spinner, Textarea } from "@usememos/ui";
import { type CSSProperties, useState } from "react";
import { type AskProject, useAskMemos } from "@/hooks/useAskMemos";
import { getErrorMessage } from "@/lib/error";
import { showErrorToast } from "@/lib/toast";
import { useTranslate } from "@/utils/i18n";

interface Props {
  project?: AskProject;
  refreshing: boolean;
  onClose: () => void;
}

const AskProjectDialog = ({ project, refreshing, onClose }: Props) => {
  const t = useTranslate();
  const { createProject, updateProject } = useAskMemos();
  const [title, setTitle] = useState(project?.title ?? "");
  const [memory, setMemory] = useState(project?.memory ?? "");
  const [saving, setSaving] = useState(false);

  const save = async () => {
    const trimmedTitle = title.trim();
    if (!trimmedTitle || saving) return;
    setSaving(true);
    try {
      if (project) {
        await updateProject(project.name, { title: trimmedTitle, memory });
      } else {
        await createProject({ title: trimmedTitle, memory });
      }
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
      <Dialog.Popup closeLabel={t("common.close")} style={{ "--mu-dialog-width": "32rem" } as CSSProperties}>
        <div className="flex flex-col gap-4">
          <Dialog.Title>{project ? t("ask.project-edit") : t("ask.project-new")}</Dialog.Title>
          <Field.Root>
            <Field.Label>{t("ask.project-title")}</Field.Label>
            <Input value={title} maxLength={256} disabled={saving} onChange={(event) => setTitle(event.target.value)} />
          </Field.Root>
          <Field.Root>
            <Field.Label>{t("ask.project-memory")}</Field.Label>
            <Textarea value={memory} rows={8} maxLength={4000} disabled={saving} onChange={(event) => setMemory(event.target.value)} />
          </Field.Root>
          {refreshing && (
            <p role="status" className="flex items-center gap-1.5 mu-caption text-mu-text-secondary">
              <Spinner size="sm" aria-hidden />
              {t("ask.project-memory-refreshing")}
            </p>
          )}
        </div>
        <Dialog.Footer>
          <Button variant="ghost" disabled={saving} onClick={onClose}>
            {t("common.cancel")}
          </Button>
          <Button variant="primary" loading={saving} disabled={!title.trim()} onClick={() => void save()}>
            {t("common.save")}
          </Button>
        </Dialog.Footer>
      </Dialog.Popup>
    </Dialog.Root>
  );
};

export default AskProjectDialog;
