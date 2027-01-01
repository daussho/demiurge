import { Badge, Button, Field, RuntimeBadge } from '../components/ui';
import { labels, type Activity, type Harness, type Lifecycle, type Project, type Session, type Task } from '../types';

const transitions: Record<Lifecycle, Lifecycle[]> = {
  TODO: ['IN_PROGRESS', 'ON_HOLD', 'COMPLETED', 'CANCELLED'],
  IN_PROGRESS: ['ON_HOLD', 'COMPLETED', 'CANCELLED'],
  ON_HOLD: ['IN_PROGRESS'],
  COMPLETED: ['IN_PROGRESS'],
  CANCELLED: ['IN_PROGRESS'],
};

type Props = {
  task: Task;
  sessions: Session[];
  activities: Activity[];
  projects: Project[];
  harnesses: Harness[];
  selectedHarness: string;
  sessionID: string;
  busy: boolean;
  adapter?: Harness;
  onClose: () => void;
  onUpdate: (id: number, data: Partial<Task>) => void;
  onSessionAction: (path: string, data?: unknown, openAfter?: boolean) => void;
  onRetryDecision: (session: Session) => void;
  onOpenViewer: (session: Session) => void;
  onSelectedHarness: (value: string) => void;
  onSessionID: (value: string) => void;
};

export function TaskDetailPage(props: Props) {
  const { task, sessions, activities, projects, harnesses, selectedHarness, sessionID, busy, adapter } = props;
  return <aside aria-label="Task details">
    <div className="detail-heading"><div><p className="eyebrow">Task #{task.id}</p><h2>{task.title}</h2></div><Button aria-label="Close task details" onClick={props.onClose}>×</Button></div>
    <section className="task-section">
      <h3>Task details</h3>
      <form key={`${task.id}:${task.title}:${task.description}:${task.project_id}`} onSubmit={event => {
        event.preventDefault();
        const data = new FormData(event.currentTarget);
        props.onUpdate(task.id, {
          title: String(data.get('title')),
          description: String(data.get('description')),
          project_id: Number(data.get('project_id')) || null,
        });
      }}>
        <Field label="Title"><input name="title" defaultValue={task.title} required /></Field>
        <Field label="Description"><textarea name="description" defaultValue={task.description} /></Field>
        <Field label="Project"><select name="project_id" defaultValue={task.project_id ?? 0}>
          <option value={0}>No project</option>
          {projects.filter(item => item.workspace_id === task.workspace_id).map(item => <option key={item.id} value={item.id}>{item.name}</option>)}
        </select></Field>
        <Button type="submit" variant="primary" disabled={busy}>Save task details</Button>
      </form>
      <Field label="Lifecycle"><select value={task.lifecycle} onChange={e => props.onUpdate(task.id, { lifecycle: e.target.value as Lifecycle })} disabled={busy}>
        <option value={task.lifecycle}>{labels[task.lifecycle]}</option>
        {transitions[task.lifecycle].map(value => <option key={value} value={value}>{labels[value]}</option>)}
      </select></Field>
    </section>
    <section className="task-section">
      <div className="section-heading"><h3>Sessions</h3><span className="muted">{sessions.length}</span></div>
      {sessions.length === 0 && <p className="muted">No linked session.</p>}
      {sessions.map(session => <div className="session-card" key={session.id}>
        <div className="section-heading"><strong>{session.harness_type}</strong>
          {session.state === 'BOUND'
            ? <RuntimeBadge state={session.runtime.toLowerCase() as 'running' | 'idle' | 'unknown' | 'error'}>Agent {session.runtime.toLowerCase()}</RuntimeBadge>
            : <Badge>Creation pending</Badge>}
        </div>
        <code className="session-id" title={session.external_id}>{session.external_id}</code>
        {session.state === 'BOUND' ? <>
          {task.lifecycle === 'IN_PROGRESS' && session.outcome === 'RESULT_READY' && <Badge tone="COMPLETED">Need Review</Badge>}
          {task.lifecycle === 'IN_PROGRESS' && session.outcome === 'NEEDS_INPUT' && <Badge tone="NEEDS_INPUT">Need Action</Badge>}
          {task.lifecycle === 'IN_PROGRESS' && session.outcome === 'UNKNOWN' && <RuntimeBadge state="unknown">Decision uncertain</RuntimeBadge>}
          {session.decision_status === 'PENDING' && <p className="muted" role="status">Evaluating recent turns…</p>}
          {session.decision_status === 'FAILED' && <p className="error" role="alert">{session.decision_error || 'Evaluation failed. Try again.'}</p>}
          {task.lifecycle === 'IN_PROGRESS' && session.runtime === 'IDLE' && session.permissions + session.forms === 0 &&
            <details className="decision-details"><summary>Decision status and actions</summary>
              <p className="muted">Classifies recent turns; it does not change task lifecycle. Manual evaluation starts immediately.</p>
              <Button disabled={busy || session.decision_status === 'PENDING'} onClick={() => props.onRetryDecision(session)}>
                {session.decision_status === 'PENDING' ? 'Evaluating…' : 'Evaluate latest turns'}
              </Button>
            </details>}
          {session.permissions + session.forms > 0 && <p className="attention-note">Needs input: {session.permissions} permission · {session.forms} question</p>}
          {session.harness_type === 'opencode' &&
            <Button onClick={() => props.onOpenViewer(session)}>Open in OpenCode</Button>}
        </> : <Button disabled={busy} onClick={() => props.onSessionAction(`/tasks/${task.id}/sessions/${session.id}/retry`)}>Retry session creation</Button>}
        <details className="session-meta"><summary>Session location</summary><p className="muted">{session.working_directory}</p></details>
      </div>)}
      {task.lifecycle === 'TODO' && sessions.length <= 1 &&
        <Button variant="primary" disabled={busy || (!sessions.length && !adapter)} onClick={() => props.onSessionAction(`/tasks/${task.id}/start`, sessions.length ? undefined : { harness_type: adapter?.type, instance_key: adapter?.instance_key }, true)}>
          {sessions[0]?.state === 'PENDING' ? 'Retry and start task' : 'Start task'}
        </Button>}
      {task.lifecycle === 'TODO' && sessions.length > 1 &&
        <Button variant="primary" disabled={busy} onClick={() => props.onUpdate(task.id, { lifecycle: 'IN_PROGRESS' })}>Start task</Button>}
      {task.lifecycle === 'ON_HOLD' && <Button variant="primary" disabled={busy} onClick={() => {
        if (sessions.length === 1) props.onSessionAction(`/tasks/${task.id}/start`, undefined, true);
        else props.onUpdate(task.id, { lifecycle: 'IN_PROGRESS' });
      }}>Resume task</Button>}
      <details className="manage-sessions">
        <summary>Add or link a session</summary>
        <Field label="Harness"><select value={selectedHarness} onChange={event => props.onSelectedHarness(event.target.value)}>
          {!harnesses.length && <option value="">No harness configured</option>}
          {harnesses.map(item => <option key={JSON.stringify([item.type, item.instance_key])} value={JSON.stringify([item.type, item.instance_key])}>{item.type} · {item.instance_key}</option>)}
        </select></Field>
        <Button disabled={busy || !adapter || sessions.some(session => session.state === 'PENDING')} onClick={() => adapter && props.onSessionAction(`/tasks/${task.id}/sessions/new`, {
          harness_type: adapter.type, instance_key: adapter.instance_key, request_key: crypto.randomUUID(),
        })}>Create new session</Button>
        {sessions.some(session => session.state === 'PENDING') && <p className="muted">Retry the pending session before creating another.</p>}
        <form onSubmit={event => {
          event.preventDefault();
          if (adapter) props.onSessionAction(`/tasks/${task.id}/sessions`, { session_id: sessionID, harness_type: adapter.type, instance_key: adapter.instance_key });
        }}>
          <Field label="Existing session ID"><input value={sessionID} onChange={event => props.onSessionID(event.target.value)} placeholder="ses_..." required /></Field>
          <Button type="submit" disabled={busy || !adapter}>Link session</Button>
        </form>
      </details>
    </section>
    <details className="task-section activity-section">
      <summary>Activity <span className="muted">{activities.length}</span></summary>
      {activities.map(item => <p key={item.id}>{item.kind.replaceAll('_', ' ')} · {item.actor} <small>{new Date(item.created_at).toLocaleString()}</small></p>)}
    </details>
  </aside>;
}
