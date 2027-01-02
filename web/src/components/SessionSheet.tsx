import { useEffect, useRef, useState } from 'react';
import { Button, Dialog } from './ui';

export function SessionSheet({ title, url, error, onClose, onOpenTab }: {
  title: string; url: string; error: string; onClose: () => void; onOpenTab: () => void;
}) {
  const dialog = useRef<HTMLDialogElement>(null);
  const [expanded, setExpanded] = useState(false);

  useEffect(() => {
    dialog.current?.showModal();
  }, []);

  return <Dialog ref={dialog} className={`session-sheet${expanded ? ' expanded' : ''}`}
    aria-labelledby="session-sheet-title" onCancel={event => { event.preventDefault(); onClose(); }}>
    <header className="session-sheet-header">
      <div><span className="eyebrow">OpenCode session</span><h2 id="session-sheet-title">{title}</h2></div>
      <div className="session-sheet-actions">
        <Button onClick={onOpenTab}>Open in new tab</Button>
        <Button className="session-sheet-expand" onClick={() => setExpanded(value => !value)}
          aria-pressed={expanded}>{expanded ? 'Exit fullscreen' : 'Fullscreen'}</Button>
        <Button onClick={onClose} aria-label="Close session">Close</Button>
      </div>
    </header>
    {error && <p className="error" role="alert">{error}</p>}
    <iframe title={`OpenCode session: ${title}`} src={url} />
  </Dialog>;
}
