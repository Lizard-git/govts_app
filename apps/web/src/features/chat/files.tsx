import { memo, useEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { request } from "../../api/http";
import { Icon } from "../../components/Icon";
import { useLocale } from "../../i18n/Locale";
import type { useUploads } from "./useUploads";

// The desktop attachment card, photo viewer and transfer queue
// (apps/desktop/frontend/src/features/chat/files.tsx) over the gateway file API.

export const fileSize = (bytes: number) => {
  if (!Number.isFinite(bytes) || bytes < 0) return "—";
  const units = ["B", "KiB", "MiB", "GiB", "TiB"];
  const unit = bytes < 1024 ? 0 : Math.min(Math.floor(Math.log(bytes) / Math.log(1024)), units.length - 1);
  return `${unit === 0 ? bytes : (bytes / 1024 ** unit).toFixed(1)} ${units[unit]}`;
};

const photo = (name: string) => /\.(png|jpe?g|webp)$/i.test(name);
const infoCache = new Map<string, Promise<{ name: string; size: number }>>();

function attachmentInfo(id: string, retry: boolean) {
  if (retry) infoCache.delete(id);
  let info = infoCache.get(id);
  if (!info) {
    info = request<{ name: string; size: number }>(`/api/files/attachments/${id}/info`);
    info.catch(() => infoCache.delete(id));
    if (infoCache.size >= 512) infoCache.delete(infoCache.keys().next().value!);
    infoCache.set(id, info);
  }
  return info;
}

export const AttachmentCard = memo(function AttachmentCard({ id }: { id: string }) {
  const { m, w } = useLocale();
  const [file, setFile] = useState<{ name: string; size: number }>();
  const [error, setError] = useState(false);
  const [attempt, setAttempt] = useState(0);
  const [previewState, setPreviewState] = useState<"loading" | "ready" | "error">("loading");
  const [previewAttempt, setPreviewAttempt] = useState(0);
  const [expanded, setExpanded] = useState(false);
  const url = `/api/files/attachments/${id}`;
  useEffect(() => {
    let disposed = false;
    setFile(undefined);
    setError(false);
    void attachmentInfo(id, attempt > 0).then((next) => { if (!disposed) setFile(next); }).catch(() => { if (!disposed) setError(true); });
    return () => { disposed = true; };
  }, [id, attempt]);
  const image = !!file && photo(file.name);
  useEffect(() => setPreviewState("loading"), [id, previewAttempt]);
  return <div className={`file-card${image ? " file-card-image" : ""}`}>
    {image && <div className="file-inline-preview">
      {previewState !== "error" ? <button className="file-thumbnail" type="button" aria-label={`${m.files.preview}: ${file.name}`} onClick={() => setExpanded(true)}>
        <img key={previewAttempt} src={`${url}/preview`} alt={file.name} decoding="async" loading="lazy"
          onLoad={() => setPreviewState("ready")} onError={() => setPreviewState("error")} />
      </button> : <div className="file-thumbnail-placeholder">
        <Icon name="file" /><span>{m.files.previewUnavailable}</span>
        <button className="file-action-button" type="button" onClick={() => setPreviewAttempt((value) => value + 1)}>{m.chat.retry}</button>
      </div>}
    </div>}
    {image && <div className="file-image-toolbar">
      <span className="file-image-name" title={`${file.name} · ${fileSize(file.size)}`}>{file.name}</span>
      <a className="file-image-download" href={url} download={file.name} title={w.files.download} aria-label={`${w.files.download}: ${file.name}`}><Icon name="download" /></a>
    </div>}
    {!image && <div className="file-card-summary"><Icon name="file" />
      <div className="file-card-info"><strong className="file-card-name" title={file?.name}>{file?.name || `#${id}`}</strong>
        {file && <small>{fileSize(file.size)}</small>}
      </div>
    </div>}
    {file && !image && <a className="file-download-button" href={url} download={file.name} title={w.files.download} aria-label={`${w.files.download}: ${file.name}`}><Icon name="download" /></a>}
    {error && <div className="file-card-error"><small role="alert">{m.files.requestFailed}</small><button className="file-action-button" type="button" onClick={() => setAttempt((value) => value + 1)}>{m.chat.retry}</button></div>}
    {expanded && file && <PhotoViewer url={url} thumbnail={`${url}/preview`} name={file.name} onClose={() => setExpanded(false)} />}
  </div>;
});

function PhotoViewer({ url, thumbnail, name, onClose }: { url: string; thumbnail: string; name: string; onClose: () => void }) {
  const { m } = useLocale();
  const photoRef = useRef<HTMLButtonElement>(null);
  const image = useRef<HTMLImageElement>(null);
  const [ready, setReady] = useState(false);
  const [failed, setFailed] = useState(false);
  const [menu, setMenu] = useState<{ x: number; y: number }>();
  const [status, setStatus] = useState("");
  const [statusError, setStatusError] = useState(false);
  useEffect(() => {
    const previous = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    photoRef.current?.focus();
    return () => { if (previous?.isConnected) previous.focus(); };
  }, []);
  const copy = () => {
    setMenu(undefined);
    const img = image.current;
    try {
      if (!navigator.clipboard?.write || typeof ClipboardItem === "undefined" || !img?.naturalWidth) throw new Error("unavailable");
      const canvas = document.createElement("canvas");
      canvas.width = img.naturalWidth; canvas.height = img.naturalHeight;
      canvas.getContext("2d")?.drawImage(img, 0, 0);
      const png = new Promise<Blob>((resolve, reject) => canvas.toBlob((blob) => blob ? resolve(blob) : reject(new Error("encode")), "image/png"));
      void navigator.clipboard.write([new ClipboardItem({ "image/png": png })])
        .then(() => { setStatusError(false); setStatus(m.files.copied); })
        .catch(() => { setStatusError(true); setStatus(m.files.copyFailed); });
    } catch { setStatusError(true); setStatus(m.files.copyFailed); }
  };
  return createPortal(<div role="dialog" aria-modal="true" aria-label={name} className="file-preview"
    onClick={(event) => { if (event.target === event.currentTarget) { if (menu) setMenu(undefined); else onClose(); } }}
    onKeyDown={(event) => { if (event.key === "Escape") { event.preventDefault(); event.stopPropagation(); if (menu) setMenu(undefined); else onClose(); } }}>
    <button ref={photoRef} type="button" className="file-preview-photo" aria-label={m.files.close} onClick={onClose}
      onContextMenu={(event) => {
        event.preventDefault();
        event.stopPropagation();
        if (!ready) return;
        setStatus("");
        setMenu({ x: Math.max(8, Math.min(event.clientX, window.innerWidth - 184)), y: Math.max(8, Math.min(event.clientY, window.innerHeight - 52)) });
      }}>
      <img ref={image} src={ready || failed ? (failed ? thumbnail : url) : url} alt={name} draggable={false}
        onLoad={() => setReady(true)} onError={() => { if (!failed) setFailed(true); }} />
    </button>
    {!ready && !failed && <div className="file-copy-status" role="status">{m.files.originalLoading}</div>}
    {failed && <div className="file-copy-status is-error" role="alert">{m.files.originalFailed}</div>}
    {menu && <div className="file-photo-menu" role="menu" aria-label={m.files.preview} style={{ left: menu.x, top: menu.y }}>
      <button role="menuitem" type="button" autoFocus onClick={copy}>{m.files.copyImage}</button>
    </div>}
    {status && <div className={`file-copy-status${statusError ? " is-error" : ""}`} role={statusError ? "alert" : "status"}>{status}</div>}
  </div>, document.body);
}

type Uploads = ReturnType<typeof useUploads>;

// TransferQueue shows the composer's uploads as the desktop transfer cards.
export function TransferQueue({ uploads }: { uploads: Uploads }) {
  const { m, w } = useLocale();
  if (!uploads.uploads.length) return null;
  return <div className="file-queue" aria-label={m.files.queue}>
    {uploads.uploads.map((upload) => {
      const ready = upload.state === "ready";
      const running = upload.state === "uploading" || upload.state === "hashing" || upload.state === "verifying";
      const state = upload.state === "error" ? upload.error ?? m.files.states.error
        : upload.state === "hashing" ? w.files.hashing
          : upload.state === "uploading" ? m.files.states.running : m.files.states[upload.state];
      const cancel = ready ? m.files.removeAttachment : m.files.cancel;
      return <div key={upload.requestId} className={`file-transfer${ready ? " is-ready" : ""}${upload.state === "error" ? " has-error" : ""}`}>
        <span className="file-transfer-icon" aria-hidden="true"><Icon name="file" /></span>
        <div className="file-transfer-info">
          <strong title={`${upload.file.name}${photo(upload.file.name) ? `\n${m.files.originalMetadata}` : ""}`}>{upload.file.name}</strong>
          <small title={state}>
            {ready ? <><span className="file-transfer-ready" role="img" aria-label={state}><Icon name="check" /></span>{fileSize(upload.file.size)}</>
              : <>{fileSize(upload.offset)} / {fileSize(upload.file.size)} · <span role={upload.state === "error" ? "alert" : undefined}>{state}</span></>}
          </small>
        </div>
        <div className="file-transfer-actions">
          {!ready && <button type="button" title={running ? m.files.pause : m.files.resume} aria-label={`${running ? m.files.pause : m.files.resume}: ${upload.file.name}`}
            onClick={() => running ? uploads.pause(upload) : void uploads.start(upload)}><Icon name={running ? "pause" : "play"} /></button>}
          <button type="button" title={cancel} aria-label={`${cancel}: ${upload.file.name}`} onClick={() => void uploads.remove(upload)}><Icon name="close" /></button>
        </div>
        {!ready && <progress value={upload.state === "verifying" || upload.state === "hashing" ? undefined : upload.offset} max={Math.max(1, upload.file.size)} aria-label={upload.file.name} />}
      </div>;
    })}
  </div>;
}
