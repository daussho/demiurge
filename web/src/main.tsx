import { useEffect, useRef, useState, type FormEvent } from 'react';
import { createRoot } from 'react-dom/client';
import { apiPrefix, request } from './api';
import { Badge, Button, Dialog, Field, RuntimeBadge, TaskCard } from './components/ui';
import './theme.css';
import './style.css';

const labels = {
  TODO: 'Todo',
  IN_PROGRESS: 'In Progress',
  ON_HOLD: 'On Hold',
  COMPLETED: 'Completed',
  CANCELLED: 'Cancelled',
} as const;
type Lifecycle = keyof typeof labels;
type Workspace = { id: number; name: string; root_dir: string };
type Project = { id: number; workspace_id: number; name: string };
type Task = { id: number; workspace_id: number; project_id: number | null; title: string; description: string; lifecycle: Lifecycle };
type Activity = { id: number; kind: string; created_at: string; actor: string };
type Runtime = 'RUNNING' | 'IDLE' | 'ERROR' | 'UNKNOWN';
type Outcome = 'NEEDS_INPUT' | 'RESULT_READY' | 'NO_ACTION' | 'UNKNOWN' | '';
type SessionStatus = { task_id: number; runtime: Runtime; permissions: number; forms: number; outcome: Outcome; confidence: number };
type Session = { id: number; harness_type: string; external_id: string; instance_key: string; working_directory: string; state: 'PENDING' | 'BOUND'; runtime: Runtime; permissions: number; forms: number; outcome: Outcome; confidence: number };
type Harness = { type: string; instance_key: string };
type Editor = 'workspace' | 'project' | 'task';

const transitions: Record<Lifecycle, Lifecycle[]> = {
  TODO: ['IN_PROGRESS', 'ON_HOLD', 'COMPLETED', 'CANCELLED'],
  IN_PROGRESS: ['ON_HOLD', 'COMPLETED', 'CANCELLED'],
  ON_HOLD: ['IN_PROGRESS'],
  COMPLETED: ['IN_PROGRESS'],
  CANCELLED: ['IN_PROGRESS'],
};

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
  const [workspaceID, setWorkspaceID] = useState(0);
  const [projectID, setProjectID] = useState(0);
  const [taskID, setTaskID] = useState(0);
  const [editor, setEditor] = useState<Editor>('task');
  const [error, setError] = useState('');
  const [dialogError, setDialogError] = useState('');
  const [busy, setBusy] = useState(false);
  const [revision, setRevision] = useState(0);
  const dialog = useRef<HTMLDialogElement>(null);
  const workspace = workspaces.find(item => item.id === workspaceID);
  const workspaceProjects = projects.filter(item => item.workspace_id === workspaceID);
  const visible = tasks.filter(task => (!workspaceID ? task.lifecycle === 'IN_PROGRESS' : task.workspace_id === workspaceID)
    && (!projectID || task.project_id === projectID));
  const task = visible.find(item => item.id === taskID);
  const adapter = harnesses.find(item => JSON.stringify([item.type, item.instance_key]) === selectedHarness);

  useEffect(() => {
    const events = new EventSource(`${apiPrefix}/board/events`);
    const refresh = () => setRevision(value => value + 1);
    events.addEventListener('ready', refresh);
    events.addEventListener('changed', refresh);
    return () => events.close();
  }, []);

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
    setWorkspaceID(id);
    setProjectID(0);
    setTaskID(0);
  }

  async function sessionAction(path: string, data?: unknown, openAfter = false) {
    setError('');
    const viewer = openAfter ? window.open('about:blank', '_blank') : null;
    if (openAfter && !viewer) {
      setError('The browser blocked the new tab. Allow pop-ups and try again.');
      return;
    }
    if (viewer) viewer.opener = null;
    setBusy(true);
    try {
      const result = await request<Session>(path, 'POST', data);
      if (viewer) await navigateViewer(result, viewer);
      setSessionID('');
      setRevision(value => value + 1);
    } catch (err) {
      viewer?.close();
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

  async function navigateViewer(session: Session, viewer: Window) {
    const result = await request<{ url: string }>(`/tasks/${task!.id}/sessions/${session.id}/viewer`, 'POST');
    const target = new URL(result.url);
    if (target.origin !== new URL(session.instance_key).origin || target.pathname !== '/' ||
      target.searchParams.get('session') !== session.external_id ||
      !new URLSearchParams(target.hash.slice(1)).get('pair')) {
      throw new Error('Invalid viewer URL.');
    }
    viewer.location.replace(target.href);
  }

  async function openViewer(session: Session) {
    const viewer = window.open('about:blank', '_blank');
    if (!viewer) {
      setError('The browser blocked the new tab. Allow pop-ups and try again.');
      return;
    }
    viewer.opener = null;
    try {
      await navigateViewer(session, viewer);
    } catch (err) {
      viewer.close();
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
          setTaskID(created.id);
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
    {error && <p className="error" role="alert">{error}</p>}
    <div className="layout">
      <nav aria-label="Workspaces">
        <Button className={!workspaceID ? 'selected' : ''} onClick={() => pickWorkspace(0)}>Home / Attention</Button>
        <p className="eyebrow">Workspaces</p>
        {workspaces.map(item => <Button key={item.id} className={item.id === workspaceID ? 'selected' : ''}
          onClick={() => pickWorkspace(item.id)}>{item.name}</Button>)}
        <Button onClick={() => openEditor('workspace')}>+ New workspace</Button>
      </nav>
      <main>
        <header className="board-heading">
          <div>
            <p className="eyebrow">{workspace ? 'Workspace' : 'Overview'}</p>
            <h1>{workspace?.name ?? 'Home / Attention'}</h1>
            {workspace && <p className="muted">{workspace.root_dir}</p>}
          </div>
          {workspace && <div className="filters">
            <select aria-label="Filter projects" value={projectID} onChange={e => setProjectID(Number(e.target.value))}>
              <option value={0}>All projects</option>
              {workspaceProjects.map(item => <option key={item.id} value={item.id}>{item.name}</option>)}
            </select>
            <Button onClick={() => openEditor('project')}>+ Project</Button>
          </div>}
        </header>
        {!workspaces.length ? <div className="empty">
          <h2>Create your first workspace</h2>
          <p className="muted">Choose a local root directory to organize tasks.</p>
          <Button variant="primary" onClick={() => openEditor('workspace')}>+ New workspace</Button>
        </div> : <div className="columns">
          {(workspace ? Object.keys(labels) as Lifecycle[] : ['IN_PROGRESS'] as const).map(status => {
            const cards = visible.filter(item => item.lifecycle === status);
            return <section key={status} className="column" aria-label={labels[status]}>
              <h2><Badge tone={status}>{labels[status]}</Badge> <span className="muted">{cards.length}</span></h2>
              {cards.map(item => {
                const runtime = boardRuntime(sessionStatuses.filter(status => status.task_id === item.id), item.lifecycle === 'IN_PROGRESS');
                return <TaskCard key={item.id} selected={item.id === taskID} onSelect={() => setTaskID(item.id)}
                meta={`#${item.id}${!workspace ? ` · ${workspaces.find(w => w.id === item.workspace_id)?.name ?? ''}` : ''}`}
                title={item.title}><RuntimeBadge state={runtime.state}>{runtime.label}</RuntimeBadge></TaskCard>;
              })}
              {!cards.length && <p className="muted">No tasks</p>}
            </section>;
          })}
        </div>}
      </main>
      {task && <aside aria-label="Task details">
        <div className="detail-heading"><p className="eyebrow">Task #{task.id}</p><Button aria-label="Close task details" onClick={() => setTaskID(0)}>×</Button></div>
        <h2>{task.title}</h2>
        <form key={`${task.id}:${task.title}:${task.description}:${task.project_id}`} onSubmit={event => {
          event.preventDefault();
          const data = new FormData(event.currentTarget);
          void update(task.id, { title: String(data.get('title')), description: String(data.get('description')), project_id: Number(data.get('project_id')) || null });
        }}>
          <Field label="Title"><input name="title" defaultValue={task.title} required /></Field>
          <Field label="Description"><textarea name="description" defaultValue={task.description} /></Field>
          <Field label="Project"><select name="project_id" defaultValue={task.project_id ?? 0}>
            <option value={0}>No project</option>
            {projects.filter(item => item.workspace_id === task.workspace_id).map(item => <option key={item.id} value={item.id}>{item.name}</option>)}
          </select></Field>
          <Button type="submit" variant="primary" disabled={busy}>Save details</Button>
        </form>
        <Field label="Lifecycle"><select value={task.lifecycle} onChange={e => void update(task.id, { lifecycle: e.target.value as Lifecycle })} disabled={busy}>
          <option value={task.lifecycle}>{labels[task.lifecycle]}</option>
          {transitions[task.lifecycle].map(value => <option key={value} value={value}>{labels[value]}</option>)}
        </select></Field>
        <div className="activity">
          <p className="eyebrow">Sessions</p>
          {sessions.length === 0 && <p className="muted">No linked session.</p>}
          {sessions.map(session => <div key={session.id}>
            <p><strong>{session.harness_type}</strong> · {session.external_id}</p>
            {session.state === 'BOUND' ? <>
              <RuntimeBadge state={session.runtime.toLowerCase() as 'running' | 'idle' | 'unknown' | 'error'}>Agent {session.runtime.toLowerCase()}</RuntimeBadge>
              {task.lifecycle === 'IN_PROGRESS' && session.outcome === 'RESULT_READY' && <Badge tone="COMPLETED">Need Review</Badge>}
              {task.lifecycle === 'IN_PROGRESS' && session.outcome === 'NEEDS_INPUT' && <Badge tone="NEEDS_INPUT">Need Action</Badge>}
              {task.lifecycle === 'IN_PROGRESS' && session.outcome === 'UNKNOWN' && <RuntimeBadge state="unknown">Decision uncertain</RuntimeBadge>}
              {task.lifecycle === 'IN_PROGRESS' && session.runtime === 'IDLE' && session.permissions + session.forms === 0 &&
                <Button disabled={busy} onClick={() => void retryDecision(session)}>Evaluate latest turns</Button>}
            </> : <Badge>Creation pending</Badge>}
            {session.state === 'BOUND' && session.permissions + session.forms > 0 && <p className="muted">Needs input: {session.permissions} permission, {session.forms} question</p>}
            <p className="muted">{session.working_directory}</p>
            {session.state === 'BOUND' && session.harness_type === 'opencode' && <>
              <Button onClick={() => void openViewer(session)}>Open session</Button>
              <p className="muted">Opens this session in OpenCode; no prompt is sent automatically.</p>
            </>}
            {session.state === 'PENDING' && <Button disabled={busy} onClick={() => void sessionAction(`/tasks/${task.id}/sessions/${session.id}/retry`)}>Retry this session</Button>}
          </div>)}
          {task.lifecycle === 'TODO' && sessions.length <= 1 &&
            <Button variant="primary" disabled={busy || (!sessions.length && !adapter)} onClick={() => void sessionAction(`/tasks/${task.id}/start`, sessions.length ? undefined : { harness_type: adapter?.type, instance_key: adapter?.instance_key }, true)}>
              {sessions[0]?.state === 'PENDING' ? 'Retry and start task' : 'Start task'}
            </Button>}
          {task.lifecycle === 'TODO' && sessions.length > 1 &&
            <Button variant="primary" disabled={busy} onClick={() => void update(task.id, { lifecycle: 'IN_PROGRESS' })}>Start task</Button>}
          {task.lifecycle === 'ON_HOLD' && <Button variant="primary" disabled={busy} onClick={() => {
            if (sessions.length === 1) {
              void sessionAction(`/tasks/${task.id}/start`, undefined, true);
            } else {
              void update(task.id, { lifecycle: 'IN_PROGRESS' });
            }
          }}>Resume task</Button>}
          {sessions.length > 1 && <p className="muted">Choose a session above to open in its harness.</p>}
          <Field label="Harness for a new or existing session"><select value={selectedHarness} onChange={event => setSelectedHarness(event.target.value)}>
            {!harnesses.length && <option value="">No harness configured</option>}
            {harnesses.map(item => <option key={JSON.stringify([item.type, item.instance_key])} value={JSON.stringify([item.type, item.instance_key])}>{item.type} · {item.instance_key}</option>)}
          </select></Field>
          <Button disabled={busy || !adapter || sessions.some(session => session.state === 'PENDING')} onClick={() => adapter && void sessionAction(`/tasks/${task.id}/sessions/new`, {
            harness_type: adapter.type, instance_key: adapter.instance_key, request_key: crypto.randomUUID(),
          })}>+ New session</Button>
          {sessions.some(session => session.state === 'PENDING') && <p className="muted">Retry the pending session before creating another.</p>}
          <form onSubmit={event => { event.preventDefault(); if (adapter) void sessionAction(`/tasks/${task.id}/sessions`, { session_id: sessionID, harness_type: adapter.type, instance_key: adapter.instance_key }); }}>
            <Field label="Bind existing session ID"><input value={sessionID} onChange={event => setSessionID(event.target.value)} placeholder="ses_..." required /></Field>
            <Button type="submit" disabled={busy || !adapter}>Bind session</Button>
          </form>
        </div>
        <div className="activity"><p className="eyebrow">Activity</p>
          {activities.map(item => <p key={item.id}>{item.kind.replaceAll('_', ' ')} · {item.actor} <small>{new Date(item.created_at).toLocaleString()}</small></p>)}
        </div>
      </aside>}
    </div>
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

function boardRuntime(statuses: SessionStatus[], active: boolean): { state: 'running' | 'idle' | 'unknown' | 'error' | 'action'; label: string } {
  if (!statuses.length) return { state: 'unknown', label: 'No monitored session' };
  const pending = active ? statuses.reduce((total, s) => total + s.permissions + s.forms, 0) : 0;
  if (pending) return { state: 'action', label: `Needs input · ${pending}` };
  if (active && statuses.some(s => s.outcome === 'NEEDS_INPUT')) return { state: 'action', label: 'Need Action' };
  if (active && statuses.some(s => s.outcome === 'RESULT_READY')) return { state: 'action', label: 'Need Review' };
  if (active && statuses.some(s => s.outcome === 'UNKNOWN')) return { state: 'unknown', label: 'Decision uncertain' };
  if (statuses.some(s => s.runtime === 'ERROR')) return { state: 'error', label: 'Session error' };
  if (statuses.some(s => s.runtime === 'RUNNING')) return { state: 'running', label: 'Agent running' };
  if (statuses.some(s => s.runtime === 'UNKNOWN')) return { state: 'unknown', label: 'Runtime unknown' };
  return { state: 'idle', label: 'Agent idle' };
}

createRoot(document.getElementById('root')!).render(<App />);
