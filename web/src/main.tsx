import { useEffect, useRef, useState, type FormEvent } from 'react';
import { createRoot } from 'react-dom/client';
import { apiPrefix, request } from './api';
import { Button, Dialog, Field } from './components/ui';
import { SessionSheet } from './components/SessionSheet';
import { BoardPage } from './pages/BoardPage';
import { TaskDetailPage } from './pages/TaskDetailPage';
import { type Activity, type Editor, type Harness, type Lifecycle, type Project, type Session, type SessionStatus, type Task, type Workspace } from './types';
import './theme.css';
import './style.css';

type Selection = { workspaceID: number; projectID: number; taskID: number };
type ToastMessage = { id: number; title: string; message: string };

function readSelection(): Selection {
  const params = new URLSearchParams(window.location.search);
  const read = (key: string) => {
    const value = Number(params.get(key));
    return Number.isSafeInteger(value) && value > 0 ? value : 0;
  };
  return { workspaceID: read('workspace'), projectID: read('project'), taskID: read('task') };
}

function App() {
  const [workspaces, setWorkspaces] = useState<Workspace[]>([]);
  const [projects, setProjects] = useState<Project[]>([]);
  const [tasks, setTasks] = useState<Task[]>([]);
  const [activities, setActivities] = useState<Activity[]>([]);
  const [sessions, setSessions] = useState<Session[]>([]);
  const [sessionStatuses, setSessionStatuses] = useState<SessionStatus[]>([]);
  const [harnesses, setHarnesses] = useState<Harness[]>([]);
  const [selectedHarness, setSelectedHarness] = useState('');
  const [sessionID, setSessionID] = useState('');
  const [selection, setSelection] = useState<Selection>(readSelection);
  const { workspaceID, projectID, taskID } = selection;
  const replaceNext = useRef(true);
  const [editor, setEditor] = useState<Editor>('task');
  const [error, setError] = useState('');
  const [dialogError, setDialogError] = useState('');
  const [busy, setBusy] = useState(false);
  const [viewer, setViewer] = useState<{ session: Session; taskID: number; title: string; url: string } | null>(null);
  const [revision, setRevision] = useState(0);
  const [toasts, setToasts] = useState<ToastMessage[]>([]);
  const dialog = useRef<HTMLDialogElement>(null);
  const previousRuntimes = useRef<Map<number, SessionStatus['runtime']> | null>(null);
  const audioContext = useRef<AudioContext | null>(null);
  const nextToastID = useRef(0);
  const workspace = workspaces.find(item => item.id === workspaceID);
  const visible = tasks.filter(task => (!workspaceID ? task.lifecycle === 'IN_PROGRESS' : task.workspace_id === workspaceID)
    && (!projectID || task.project_id === projectID));
  const task = visible.find(item => item.id === taskID);
  const adapter = harnesses.find(item => JSON.stringify([item.type, item.instance_key]) === selectedHarness);

  useEffect(() => {
    const onPopState = () => {
      replaceNext.current = true;
      setSelection(readSelection());
    };
    window.addEventListener('popstate', onPopState);
    return () => window.removeEventListener('popstate', onPopState);
  }, []);

  useEffect(() => {
    const url = new URL(window.location.href);
    for (const [key, value] of [
      ['workspace', workspaceID],
      ['project', projectID],
      ['task', taskID],
    ] as const) {
      if (value > 0) url.searchParams.set(key, String(value));
      else url.searchParams.delete(key);
    }
    const method = replaceNext.current ? 'replaceState' : 'pushState';
    replaceNext.current = false;
    window.history[method](null, '', `${url.pathname}${url.search}${url.hash}`);
  }, [workspaceID, projectID, taskID]);

  useEffect(() => {
    const events = new EventSource(`${apiPrefix}/board/events`);
    const refresh = () => setRevision(value => value + 1);
    events.addEventListener('ready', refresh);
    events.addEventListener('changed', refresh);
    return () => events.close();
  }, []);

  useEffect(() => {
    const unlockAudio = () => {
      if (!window.AudioContext || audioContext.current) return;
      const context = new AudioContext();
      audioContext.current = context;
      void context.resume().catch(() => undefined);
      window.removeEventListener('pointerdown', unlockAudio);
      window.removeEventListener('keydown', unlockAudio);
    };
    window.addEventListener('pointerdown', unlockAudio);
    window.addEventListener('keydown', unlockAudio);
    return () => {
      window.removeEventListener('pointerdown', unlockAudio);
      window.removeEventListener('keydown', unlockAudio);
      void audioContext.current?.close();
      audioContext.current = null;
    };
  }, []);

  useEffect(() => {
    const previous = previousRuntimes.current;
    const current = new Map(sessionStatuses.map(status => [status.session_id, status.runtime]));
    if (previous) {
      for (const status of sessionStatuses) {
        const before = previous.get(status.session_id);
        if (before !== 'RUNNING' || (status.runtime !== 'IDLE' && status.runtime !== 'ERROR')) continue;
        const taskTitle = tasks.find(item => item.id === status.task_id)?.title;
        const message = status.runtime === 'ERROR'
          ? `Sesi${taskTitle ? ` “${taskTitle}”` : ''} berhenti karena error.`
          : `Sesi${taskTitle ? ` “${taskTitle}”` : ''} selesai dan sekarang idle.`;
        const id = ++nextToastID.current;
        setToasts(items => [...items.slice(-2), {
          id,
          title: status.runtime === 'ERROR' ? 'Sesi berhenti' : 'Sesi selesai',
          message,
        }]);
        window.setTimeout(() => setToasts(items => items.filter(item => item.id !== id)), 8000);
        playSessionChime(audioContext.current);
      }
    }
    previousRuntimes.current = current;
  }, [sessionStatuses, tasks]);

  useEffect(() => {
    const controller = new AbortController();
    const get = <T,>(path: string) => request<T>(path, 'GET', undefined, controller.signal);
    Promise.all([get<Workspace[]>('/workspaces'), get<Project[]>('/projects'), get<Task[]>('/tasks'), get<Harness[]>('/harnesses'), get<SessionStatus[]>('/board/session-statuses')])
      .then(([nextWorkspaces, nextProjects, nextTasks, nextHarnesses, nextStatuses]) => {
        setWorkspaces(nextWorkspaces);
        setProjects(nextProjects);
        setTasks(nextTasks);
        setHarnesses(nextHarnesses);
        setSessionStatuses(nextStatuses);
        setSelectedHarness(current => nextHarnesses.some(item => JSON.stringify([item.type, item.instance_key]) === current) ? current :
          nextHarnesses.length ? JSON.stringify([nextHarnesses[0].type, nextHarnesses[0].instance_key]) : '');
      })
      .catch(err => { if (!controller.signal.aborted) setError(err.message); });
    return () => controller.abort();
  }, [revision]);

  useEffect(() => {
    const controller = new AbortController();
    setActivities([]);
    setSessions([]);
    if (task?.id) {
      request<Activity[]>(`/tasks/${task.id}/activities`, 'GET', undefined, controller.signal)
        .then(setActivities)
        .catch(err => { if (!controller.signal.aborted) setError(err.message); });
      request<Session[]>(`/tasks/${task.id}/sessions`, 'GET', undefined, controller.signal)
        .then(setSessions)
        .catch(err => { if (!controller.signal.aborted) setError(err.message); });
    }
    return () => controller.abort();
  }, [task?.id, revision]);

  function pickWorkspace(id: number) {
    setSelection({ workspaceID: id, projectID: 0, taskID: 0 });
  }

  async function sessionAction(path: string, data?: unknown, openAfter = false) {
    setError('');
    setBusy(true);
    try {
      const result = await request<Session>(path, 'POST', data);
      if (openAfter && task) await openViewer(result, task.id, task.title);
      setSessionID('');
      setRevision(value => value + 1);
    } catch (err) {
      setError((err as Error).message);
      setRevision(value => value + 1);
    } finally {
      setBusy(false);
    }
  }

  async function retryDecision(session: Session) {
    try {
      await request<{ status: string }>(`/tasks/${task!.id}/sessions/${session.id}/decision/retry`, 'POST');
      setRevision(value => value + 1);
    } catch (err) {
      setError((err as Error).message);
    }
  }

  async function viewerURL(session: Session, selectedTaskID: number) {
    const result = await request<{ url: string }>(`/tasks/${selectedTaskID}/sessions/${session.id}/viewer`, 'POST');
    const target = new URL(result.url);
    if (target.origin !== new URL(session.instance_key).origin || target.pathname !== '/' ||
      target.searchParams.get('session') !== session.external_id ||
      !new URLSearchParams(target.hash.slice(1)).get('pair')) {
      throw new Error('Invalid viewer URL.');
    }
    return target.href;
  }

  async function openViewer(session: Session, selectedTaskID = task!.id, title = task!.title) {
    setError('');
    try {
      const url = await viewerURL(session, selectedTaskID);
      setViewer({ session, taskID: selectedTaskID, title, url });
    } catch (err) {
      setError((err as Error).message);
    }
  }

  async function openViewerTab(session: Session, selectedTaskID: number) {
    setError('');
    const tab = window.open('about:blank', '_blank');
    if (!tab) {
      setError('The browser blocked the new tab. Allow pop-ups and try again.');
      return;
    }
    tab.opener = null;
    try {
      tab.location.replace(await viewerURL(session, selectedTaskID));
    } catch (err) {
      tab.close();
      setError((err as Error).message);
    }
  }

  function openEditor(kind: Editor) {
    setEditor(kind);
    setDialogError('');
    dialog.current?.querySelector('form')?.reset();
    dialog.current?.showModal();
  }

  async function create(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const data = new FormData(event.currentTarget);
    setBusy(true);
    setDialogError('');
    try {
      switch (editor) {
        case 'workspace': {
          const created = await request<Workspace>('/workspaces', 'POST', { name: data.get('name'), root_dir: data.get('root_dir') });
          pickWorkspace(created.id);
          break;
        }
        case 'project':
          await request<Project>('/projects', 'POST', { workspace_id: workspaceID, name: data.get('name'), description: data.get('description') });
          break;
        case 'task': {
          const target = Number(data.get('workspace_id'));
          const created = await request<Task>('/tasks', 'POST', {
            workspace_id: target,
            project_id: target === workspaceID ? projectID || null : null,
            title: data.get('title'),
          });
          if (target !== workspaceID) pickWorkspace(target);
          setSelection(current => ({ ...current, taskID: created.id }));
          break;
        }
      }
      setRevision(value => value + 1);
      dialog.current?.close();
    } catch (err) {
      setDialogError((err as Error).message);
    } finally {
      setBusy(false);
    }
  }

  async function update(id: number, data: Partial<Task>) {
    setError('');
    setBusy(true);
    try {
      const saved = await request<Task>(`/tasks/${id}`, 'PATCH', data);
      setTasks(current => current.map(item => item.id === saved.id ? saved : item));
      setRevision(value => value + 1);
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(false);
    }
  }

  return <>
    <header className="topbar">
      <strong><span className="mark" aria-hidden="true">D</span> Demiurge</strong>
      <Button variant="primary" onClick={() => openEditor('task')} disabled={!workspaces.length}>+ Quick Capture</Button>
    </header>
    <div className="toast-region" aria-live="polite" aria-relevant="additions">
      {toasts.map(toast => <section className="session-toast" role="status" key={toast.id}>
        <div><strong>{toast.title}</strong><p>{toast.message}</p></div>
        <button aria-label="Dismiss notification" onClick={() => setToasts(items => items.filter(item => item.id !== toast.id))}>×</button>
      </section>)}
    </div>
    {error && <p className="error" role="alert">{error}</p>}
    <div className="layout">
      <BoardPage workspaces={workspaces} workspace={workspace} workspaceProjects={projects.filter(item => item.workspace_id === workspaceID)}
        projectID={projectID} visible={visible} taskID={taskID} sessionStatuses={sessionStatuses}
        onPickWorkspace={pickWorkspace}
        onPickProject={id => setSelection(current => ({ ...current, projectID: id, taskID: 0 }))}
        onPickTask={id => setSelection(current => ({ ...current, taskID: id }))}
        onCreateWorkspace={() => openEditor('workspace')} onCreateProject={() => openEditor('project')} />
      {task && <TaskDetailPage task={task} sessions={sessions} activities={activities} projects={projects}
        harnesses={harnesses} selectedHarness={selectedHarness} sessionID={sessionID} busy={busy} adapter={adapter}
        onClose={() => setSelection(current => ({ ...current, taskID: 0 }))}
        onUpdate={(id, data) => void update(id, data)}
        onSessionAction={(path, data, openAfter) => void sessionAction(path, data, openAfter)}
        onRetryDecision={session => void retryDecision(session)} onOpenViewer={session => void openViewer(session)}
        onSelectedHarness={setSelectedHarness} onSessionID={setSessionID} />}
    </div>
    {viewer && <SessionSheet title={viewer.title} url={viewer.url} error={error} onClose={() => { setViewer(null); setError(''); }}
      onOpenTab={() => void openViewerTab(viewer.session, viewer.taskID)} />}
    <Dialog ref={dialog} aria-labelledby="editor-title" onCancel={event => { if (busy) event.preventDefault(); }}>
      <form key={editor} onSubmit={create}>
        <h2 id="editor-title">{editor === 'task' ? 'Quick Capture' : `New ${editor}`}</h2>
        {dialogError && <p className="error" role="alert">{dialogError}</p>}
        {editor === 'workspace' && <>
          <Field label="Name"><input name="name" required /></Field>
          <Field label="Root directory"><input name="root_dir" placeholder="/absolute/path" required /></Field>
        </>}
        {editor === 'project' && <>
          <Field label="Name"><input name="name" required /></Field>
          <Field label="Description"><textarea name="description" /></Field>
        </>}
        {editor === 'task' && <>
          <Field label="Title"><input name="title" required /></Field>
          <Field label="Workspace"><select name="workspace_id" defaultValue={workspaceID || workspaces[0]?.id} required>
            {workspaces.map(item => <option key={item.id} value={item.id}>{item.name}</option>)}
          </select></Field>
        </>}
        <div className="filters"><Button onClick={() => dialog.current?.close()} disabled={busy}>Cancel</Button>
          <Button type="submit" variant="primary" disabled={busy}>{editor === 'task' ? 'Save to Todo' : 'Create'}</Button></div>
      </form>
    </Dialog>
  </>;
}

function playSessionChime(context: AudioContext | null) {
  if (!context || context.state !== 'running') return;
  const now = context.currentTime;
  [660, 880].forEach((frequency, index) => {
    const start = now + index * 0.14;
    const oscillator = context.createOscillator();
    const gain = context.createGain();
    oscillator.type = 'sine';
    oscillator.frequency.setValueAtTime(frequency, start);
    gain.gain.setValueAtTime(0.0001, start);
    gain.gain.exponentialRampToValueAtTime(0.12, start + 0.015);
    gain.gain.exponentialRampToValueAtTime(0.0001, start + 0.18);
    oscillator.connect(gain);
    gain.connect(context.destination);
    oscillator.start(start);
    oscillator.stop(start + 0.19);
  });
}

createRoot(document.getElementById('root')!).render(<App />);
