export const labels = {
  TODO: 'Todo',
  IN_PROGRESS: 'In Progress',
  ON_HOLD: 'On Hold',
  COMPLETED: 'Completed',
  CANCELLED: 'Cancelled',
} as const;

export type Lifecycle = keyof typeof labels;
export type Workspace = { id: number; name: string; root_dir: string };
export type Project = { id: number; workspace_id: number; name: string };
export type Task = { id: number; workspace_id: number; project_id: number | null; title: string; description: string; lifecycle: Lifecycle };
export type Activity = { id: number; kind: string; created_at: string; actor: string };
export type Runtime = 'RUNNING' | 'IDLE' | 'ERROR' | 'UNKNOWN';
export type Outcome = 'NEEDS_INPUT' | 'RESULT_READY' | 'NO_ACTION' | 'UNKNOWN' | '';
export type SessionStatus = { task_id: number; session_id: number; runtime: Runtime; permissions: number; forms: number; outcome: Outcome; confidence: number; decision_status: '' | 'PENDING' | 'READY' | 'FAILED'; decision_error: string };
export type Session = { id: number; harness_type: string; external_id: string; instance_key: string; working_directory: string; state: 'PENDING' | 'BOUND'; runtime: Runtime; permissions: number; forms: number; outcome: Outcome; confidence: number; decision_status: '' | 'PENDING' | 'READY' | 'FAILED'; decision_error: string };
export type Harness = { type: string; instance_key: string };
export type Editor = 'workspace' | 'project' | 'task';
