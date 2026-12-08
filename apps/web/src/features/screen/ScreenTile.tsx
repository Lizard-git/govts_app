import { useEffect, useRef, useState } from "react";
import { Icon } from "../../components/Icon";
import { useLocale } from "../../i18n/Locale";

// Screen shares on the stage use the desktop card (stage-screen-card). The
// desktop opens a stream in its own window; the browser shows it in the stage.

export function ScreenStageTile({ owner, own, advertised, canWatch, preview, onWatch }: {
  owner: string; own: boolean; advertised: boolean; canWatch: boolean; preview?: MediaStream; onWatch?: () => void;
}) {
  const { m, w } = useLocale();
  const name = own ? w.screen.own : m.screen.tileName(owner);
  return <div className="stage-participant-group">
    <div className="stage-screen stage-screen-card" aria-label={own ? w.screen.own : m.screen.card(owner)}>
      {preview ? <div className="stage-screen-preview"><ScreenVideo stream={preview} own title={m.screen.selfPreview} /></div>
        : <span className="stage-screen-icon"><Icon name="screen" /></span>}
      <span className="stage-screen-name" title={name}>{name}</span>
      {own ? <span className="stage-state-label">{advertised ? m.screen.live : w.screen.starting}</span>
        : canWatch ? <button type="button" onClick={onWatch}>{m.screen.watch}</button>
          : <span className="stage-state-label">{w.screen.unavailable}</span>}
    </div>
  </div>;
}

export function ScreenViewer({ current, streams, preview, onWatch, onClose }: {
  current: { id: string; owner: string };
  streams: { id: string; owner: string }[];
  preview?: MediaStream;
  onWatch: (id: string) => void;
  onClose: () => void;
}) {
  const { m, w } = useLocale();
  const panel = useRef<HTMLElement>(null);
  const [fullscreen, setFullscreen] = useState(false);
  const [notice, setNotice] = useState("");
  const title = m.screen.tile(current.owner);

  useEffect(() => {
    const changed = () => setFullscreen(!!panel.current && panel.current === document.fullscreenElement);
    document.addEventListener("fullscreenchange", changed);
    return () => document.removeEventListener("fullscreenchange", changed);
  }, []);

  async function toggleFullscreen() {
    const element = panel.current;
    if (!element) return;
    setNotice("");
    try {
      if (document.fullscreenElement === element) await document.exitFullscreen();
      else await element.requestFullscreen();
    } catch {
      setNotice(w.screen.fullscreenFailed);
    }
  }

  const fullscreenLabel = fullscreen ? w.screen.exitFullscreen : m.screen.fullscreen;
  return <section className="web-screen-viewer" ref={panel} aria-label={title}>
    <header className="screen-viewer-toolbar">
      <div><strong title={title}>{title}</strong><span>{preview ? m.screen.live : m.screen.connecting}</span></div>
      {streams.length > 1 && <select value={current.id} title={w.screen.choose} aria-label={w.screen.choose} onChange={(event) => onWatch(event.target.value)}>
        {streams.map(({ id, owner }) => <option key={id} value={id}>{owner}</option>)}
      </select>}
      {document.fullscreenEnabled && <button type="button" aria-label={fullscreenLabel} title={fullscreenLabel} onClick={() => void toggleFullscreen()}>
        <Icon name={fullscreen ? "exitFullscreen" : "fullscreen"} /></button>}
      <button type="button" aria-label={m.screen.close} title={m.screen.close} onClick={onClose}><Icon name="close" /></button>
    </header>
    <div className="web-screen-media">
      {preview ? <ScreenVideo stream={preview} own={false} title={title} />
        : <div className="web-screen-loading" role="status"><span className="connection-progress-dot" aria-hidden="true" />{w.screen.loading}</div>}
      {notice && <p className="web-screen-notice" role="status">{notice}</p>}
    </div>
  </section>;
}

function ScreenVideo({ stream, own, title }: { stream: MediaStream; own: boolean; title: string }) {
  const player = useRef<HTMLVideoElement>(null);
  useEffect(() => {
    const video = player.current;
    if (!video) return;
    video.srcObject = stream;
    void video.play().catch(() => undefined);
    return () => { video.srcObject = null; };
  }, [stream]);
  return <video ref={player} aria-label={title} controls={!own} autoPlay muted={own} playsInline />;
}
