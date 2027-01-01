import { useEffect, useRef, useState, type FormEvent } from 'react';
import { createRoot } from 'react-dom/client';
import { apiPrefix, request } from './api';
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
    Promise.all([get<Workspace[]>('/workspaces'), get<Project[]>('/projects'), get<Task[]>('/tasks')])
      .then(([nextWorkspaces, nextProjects, nextTasks]) => {
        setWorkspaces(nextWorkspaces);
        setProjects(nextProjects);
        setTasks(nextTasks);
      })
      .catch(err => { if (!controller.signal.aborted) setError(err.message); });
    return () => controller.abort();
  }, [revision]);

  useEffect(() => {
    const controller = new AbortController();
    setActivities([]);
    if (task?.id) {
      request<Activity[]>(`/tasks/${task.id}/activities`, 'GET', undefined, controller.signal)
        .then(setActivities)
        .catch(err => { if (!controller.signal.aborted) setError(err.message); });
    }
    return () => controller.abort();
  }, [task?.id, revision]);

  function pickWorkspace(id: number) {
    setWorkspaceID(id);
    setProjectID(0);
    setTaskID(0);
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
      <button className="primary" onClick={() => openEditor('task')} disabled={!workspaces.length}>+ Quick Capture</button>
    </header>
    {error && <p className="error" role="alert">{error}</p>}
    <div className="layout">
      <nav aria-label="Workspaces">
        <button className={!workspaceID ? 'selected' : ''} onClick={() => pickWorkspace(0)}>Home / Attention</button>
        <p className="eyebrow">Workspaces</p>
        {workspaces.map(item => <button key={item.id} className={item.id === workspaceID ? 'selected' : ''}
          onClick={() => pickWorkspace(item.id)}>{item.name}</button>)}
        <button onClick={() => openEditor('workspace')}>+ New workspace</button>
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
            <button onClick={() => openEditor('project')}>+ Project</button>
          </div>}
        </header>
        {!workspaces.length ? <div className="empty">
          <h2>Create your first workspace</h2>
          <p className="muted">Choose a local root directory to organize tasks.</p>
          <button className="primary" onClick={() => openEditor('workspace')}>+ New workspace</button>
        </div> : <div className="columns">
          {(workspace ? Object.keys(labels) as Lifecycle[] : ['IN_PROGRESS'] as const).map(status => {
            const cards = visible.filter(item => item.lifecycle === status);
            return <section key={status} className="column" aria-label={labels[status]}>
              <h2><span className={`badge ${status}`}>{labels[status]}</span> <span className="muted">{cards.length}</span></h2>
              {cards.map(item => <button key={item.id} type="button" className="card" aria-pressed={item.id === taskID} onClick={() => setTaskID(item.id)}>
                <span className="muted">#{item.id}{!workspace && ` · ${workspaces.find(w => w.id === item.workspace_id)?.name ?? ''}`}</span>
                <strong>{item.title}</strong>
                <span className="badge">No session</span>
              </button>)}
              {!cards.length && <p className="muted">No tasks</p>}
            </section>;
          })}
        </div>}
      </main>
      {task && <aside aria-label="Task details">
        <div className="detail-heading"><p className="eyebrow">Task #{task.id}</p><button aria-label="Close task details" onClick={() => setTaskID(0)}>×</button></div>
        <h2>{task.title}</h2>
        <form key={`${task.id}:${task.title}:${task.description}:${task.project_id}`} onSubmit={event => {
          event.preventDefault();
          const data = new FormData(event.currentTarget);
          void update(task.id, { title: String(data.get('title')), description: String(data.get('description')), project_id: Number(data.get('project_id')) || null });
        }}>
          <label>Title<input name="title" defaultValue={task.title} required /></label>
          <label>Description<textarea name="description" defaultValue={task.description} /></label>
          <label>Project<select name="project_id" defaultValue={task.project_id ?? 0}>
            <option value={0}>No project</option>
            {projects.filter(item => item.workspace_id === task.workspace_id).map(item => <option key={item.id} value={item.id}>{item.name}</option>)}
          </select></label>
          <button className="primary" disabled={busy}>Save details</button>
        </form>
        <label>Lifecycle<select value={task.lifecycle} onChange={e => void update(task.id, { lifecycle: e.target.value as Lifecycle })} disabled={busy}>
          <option value={task.lifecycle}>{labels[task.lifecycle]}</option>
          {transitions[task.lifecycle].map(value => <option key={value} value={value}>{labels[value]}</option>)}
        </select></label>
        <div className="activity"><p className="eyebrow">Activity</p>
          {activities.map(item => <p key={item.id}>{item.kind.replaceAll('_', ' ')} · {item.actor} <small>{new Date(item.created_at).toLocaleString()}</small></p>)}
        </div>
      </aside>}
    </div>
    <dialog ref={dialog} aria-labelledby="editor-title" onCancel={event => { if (busy) event.preventDefault(); }}>
      <form key={editor} onSubmit={create}>
        <h2 id="editor-title">{editor === 'task' ? 'Quick Capture' : `New ${editor}`}</h2>
        {dialogError && <p className="error" role="alert">{dialogError}</p>}
        {editor === 'workspace' && <>
          <label>Name<input name="name" required /></label>
          <label>Root directory<input name="root_dir" placeholder="/absolute/path" required /></label>
        </>}
        {editor === 'project' && <>
          <label>Name<input name="name" required /></label>
          <label>Description<textarea name="description" /></label>
        </>}
        {editor === 'task' && <>
          <label>Title<input name="title" required /></label>
          <label>Workspace<select name="workspace_id" defaultValue={workspaceID || workspaces[0]?.id} required>
            {workspaces.map(item => <option key={item.id} value={item.id}>{item.name}</option>)}
          </select></label>
        </>}
        <div className="filters"><button type="button" onClick={() => dialog.current?.close()} disabled={busy}>Cancel</button>
          <button className="primary" disabled={busy}>{editor === 'task' ? 'Save to Todo' : 'Create'}</button></div>
      </form>
    </dialog>
  </>;
}

createRoot(document.getElementById('root')!).render(<App />);
