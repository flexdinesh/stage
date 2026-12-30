import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useCallback, useEffect, useRef, useState } from "react";
import { keys, useHarnesses, useMachines } from "../api/queries.ts";
import type { ProjectGroup } from "../api/types.ts";
import { recentFirst, workspaceMachines } from "../lib/projectGroups.ts";
import { useApi } from "../platform/context.tsx";
import { IconImage } from "./icons.tsx";
import { MachinesLabel } from "./MachineLabel.tsx";
import { defaultIcon, ProjectIcon, projectColors } from "./ProjectIcon.tsx";
import { Button, Drawer, ErrorText, Input, Muted, Panel, Segmented, SwatchPicker } from "./ui.tsx";

type Source = "Automatic" | "Image" | "Initials";
const sources: Source[] = ["Automatic", "Image", "Initials"];

export function ProjectIconDrawer({ group, onClose }: { group: ProjectGroup; onClose: () => void }) {
  const { id, title, icon, automaticIcon } = group;
  const api = useApi();
  const qc = useQueryClient();
  const harnesses = useHarnesses();
  const machines = recentFirst(workspaceMachines(group.members, useMachines().machines), group.recentMachineIds ?? []);
  const base = defaultIcon(id, title);
  const [source, setSource] = useState<Source>(icon == null ? "Automatic" : icon.imageKey ? "Image" : "Initials");
  const [initials, setInitials] = useState(icon?.initials ?? base.initials);
  const [color, setColor] = useState(icon?.color ?? automaticIcon?.color ?? base.color);
  const [file, setFile] = useState<File>();
  const [upload, setUpload] = useState<string>();
  const [error, setError] = useState("");
  const input = useRef<HTMLInputElement>(null);
  const save = useMutation({
    mutationFn: () => {
      if (source === "Automatic") return api.setProjectIcon(id, { automatic: true });
      if (source === "Initials") return api.setProjectIcon(id, { initials, color });
      return file === undefined ? Promise.resolve() : api.setProjectIcon(id, file);
    },
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.projects }),
  });
  const choose = useCallback((f: File | undefined) => {
    if (!f || save.isPending) return;
    setSource("Image");
    setUpload(undefined);
    if (!["image/png", "image/jpeg", "image/webp"].includes(f.type) || f.size > 5 << 20) {
      setError("Choose a PNG, JPEG or WebP up to 5 MB.");
      setFile(undefined);
      return;
    }
    setError("");
    setFile(f);
  }, [save.isPending]);
  useEffect(() => {
    const paste = (e: ClipboardEvent) => {
      const f = e.clipboardData?.files[0];
      if (f) {
        e.preventDefault();
        choose(f);
      }
    };
    document.addEventListener("paste", paste);
    return () => document.removeEventListener("paste", paste);
  }, [choose]);
  useEffect(() => {
    if (!file) return;
    const url = URL.createObjectURL(file);
    const img = new Image();
    const controller = new AbortController();
    img.addEventListener("load", () => {
      if (Math.max(img.naturalWidth, img.naturalHeight) > 4096) setError("Choose an image up to 4096 pixels per side.");
      else setUpload(url);
    }, { signal: controller.signal });
    img.addEventListener("error", () => setError("Couldn’t read this image. Choose another file."), { signal: controller.signal });
    img.src = url;
    return () => {
      controller.abort();
      URL.revokeObjectURL(url);
    };
  }, [file]);

  const invalid = source === "Initials" ? !initials || /\s/u.test(initials) :
    source === "Image" && (error !== "" || (file ? !upload : !icon?.imageKey));
  const preview = source === "Automatic" ? automaticIcon : source === "Initials" ? { initials: initials || base.initials, color } :
    icon?.imageKey ? icon : null;
  const mark = (size: 16 | 24 | 48) => (
    <ProjectIcon id={id} title={title} size={size} preview={preview ?? null} upload={source === "Image" ? upload : undefined} />
  );
  const connection = automaticIcon?.connectionId;
  return (
    <Drawer title="Change project icon" onClose={onClose} footer={
      <>
        <span className="grow" />
        <Button onClick={onClose}>Cancel</Button>
        <Button variant="primary" disabled={invalid || save.isPending} onClick={() => save.mutate(undefined, { onSuccess: onClose })}>
          Save icon
        </Button>
      </>
    }>
      <div className="space-y-5 pt-1 text-ui" onDragOver={(e) => e.preventDefault()}
        onDrop={(e) => { e.preventDefault(); choose(e.dataTransfer.files[0]); }}>
        <div className="flex items-center gap-3">
          {mark(48)}
          <div className="min-w-0">
            <div className="truncate font-mono text-title font-semibold">{title}</div>
            <Muted>Visible to everyone on this project.</Muted>
          </div>
        </div>
        <Segmented fill label="Icon source" value={source} options={sources.map((value) => ({ value, label: value }))} onChange={setSource} />
        {source === "Automatic" ? (
          <div>
            <div className="font-medium">{connection === undefined ? "From project name" : `From ${harnesses.name(connection)}`}</div>
            <Muted>{connection === undefined ? "Uses the first letter until a connected app supplies an icon." :
              "Updates when the connected app changes its icon."}</Muted>
          </div>
        ) : source === "Image" ? (
          <div className="rounded-panel border border-dashed border-line-strong p-5 text-center">
            <input hidden type="file" ref={input} accept="image/png,image/jpeg,image/webp"
              onChange={(e) => { choose(e.target.files?.[0]); e.target.value = ""; }} />
            <Button onClick={() => input.current?.click()}><IconImage />{upload || icon?.imageKey ? "Replace image" : "Choose image"}</Button>
            <Muted className="mt-2">Drop or paste an image here.<br />PNG, JPEG or WebP, up to 5 MB.</Muted>
            {error && <ErrorText error={error} />}
          </div>
        ) : (
          <div className="font-medium">
            <label className="mb-4 flex items-center gap-3">
              Initials
              <span className="w-16"><Input className="text-center font-mono" value={initials}
                onChange={(e) => setInitials(Array.from(e.target.value.toUpperCase()).slice(0, 2).join(""))} /></span>
              <span className="text-small font-normal text-muted">1 or 2 characters</span>
            </label>
            <div className="mb-1.5">Color</div>
            <SwatchPicker label="Color" options={projectColors} value={color} onChange={setColor} />
          </div>
        )}
        <Panel title="Preview" flush>
          <div className="mx-3.5 divide-y divide-line font-mono text-meta">
            <div className="flex min-h-12 items-center gap-2.5 py-2.5">
              {mark(24)}
              <div className="min-w-0">
                <div className="truncate text-detail font-medium">{title}</div>
                {machines.length > 0 && <MachinesLabel machines={machines} className="text-meta-sm text-muted" />}
              </div>
              <span className="ml-auto shrink-0 text-meta-sm text-muted">Projects</span>
            </div>
            <div className="flex min-h-12 items-center gap-1">
              {mark(16)}<span className="truncate">{title}</span>
              <span className="ml-auto shrink-0 text-meta-sm text-muted">Task list</span>
            </div>
          </div>
        </Panel>
        <ErrorText error={save.error} />
      </div>
    </Drawer>
  );
}
