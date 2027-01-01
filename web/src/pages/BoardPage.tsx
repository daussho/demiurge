import { Badge, Button, RuntimeBadge, TaskCard } from '../components/ui';
import { labels, type Lifecycle, type Project, type SessionStatus, type Task, type Workspace } from '../types';

type Props = {
  workspaces: Workspace[];
  workspace?: Workspace;
  workspaceProjects: Project[];
  projectID: number;
  visible: Task[];
  taskID: number;
  sessionStatuses: SessionStatus[];
  onPickWorkspace: (id: number) => void;
  onPickProject: (id: number) => void;
  onPickTask: (id: number) => void;
  onCreateWorkspace: () => void;
  onCreateProject: () => void;
};

export function BoardPage(props: Props) {
  const { workspaces, workspace, workspaceProjects, projectID, visible, taskID, sessionStatuses } = props;
  return <>
    <nav aria-label="Workspaces">
      <Button className={!workspace ? 'selected' : ''} onClick={() => props.onPickWorkspace(0)}>Home / Attention</Button>
      <p className="eyebrow">Workspaces</p>
      {workspaces.map(item => <Button key={item.id} className={item.id === workspace?.id ? 'selected' : ''}
        onClick={() => props.onPickWorkspace(item.id)}>{item.name}</Button>)}
      <Button onClick={props.onCreateWorkspace}>+ New workspace</Button>
    </nav>
    <main>
      <header className="board-heading">
        <div>
          <p className="eyebrow">{workspace ? 'Workspace' : 'Overview'}</p>
          <h1>{workspace?.name ?? 'Home / Attention'}</h1>
          {workspace && <p className="muted">{workspace.root_dir}</p>}
        </div>
        {workspace && <div className="filters">
          <select aria-label="Filter projects" value={projectID} onChange={e => props.onPickProject(Number(e.target.value))}>
            <option value={0}>All projects</option>
            {workspaceProjects.map(item => <option key={item.id} value={item.id}>{item.name}</option>)}
          </select>
          <Button onClick={props.onCreateProject}>+ Project</Button>
        </div>}
      </header>
      {!workspaces.length ? <div className="empty">
        <h2>Create your first workspace</h2>
        <p className="muted">Choose a local root directory to organize tasks.</p>
        <Button variant="primary" onClick={props.onCreateWorkspace}>+ New workspace</Button>
      </div> : <div className="columns">
        {(workspace ? Object.keys(labels) as Lifecycle[] : ['IN_PROGRESS'] as const).map(status => {
          const cards = visible.filter(item => item.lifecycle === status);
          return <section key={status} className="column" aria-label={labels[status]}>
            <h2><Badge tone={status}>{labels[status]}</Badge> <span className="muted">{cards.length}</span></h2>
            {cards.map(item => {
              const runtime = boardRuntime(sessionStatuses.filter(value => value.task_id === item.id), item.lifecycle === 'IN_PROGRESS');
              return <TaskCard key={item.id} selected={item.id === taskID} onSelect={() => props.onPickTask(item.id)}
                meta={`#${item.id}${!workspace ? ` · ${workspaces.find(w => w.id === item.workspace_id)?.name ?? ''}` : ''}`}
                title={item.title}><RuntimeBadge state={runtime.state}>{runtime.label}</RuntimeBadge></TaskCard>;
            })}
            {!cards.length && <p className="muted">No tasks</p>}
          </section>;
        })}
      </div>}
    </main>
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
