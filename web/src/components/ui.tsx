import { type ButtonHTMLAttributes, type ComponentPropsWithRef, type ReactNode } from 'react';

type ButtonProps = ButtonHTMLAttributes<HTMLButtonElement> & { variant?: 'primary' | 'default' };

export function Button({ variant = 'default', className = '', type = 'button', ...props }: ButtonProps) {
  return <button type={type} className={[variant === 'primary' ? 'primary' : '', className].filter(Boolean).join(' ')} {...props} />;
}

export function Field({ label, children }: { label: string; children: ReactNode }) {
  return <label>{label}{children}</label>;
}

export function Badge({ children, tone }: { children: ReactNode; tone?: string }) {
  return <span className={['badge', tone].filter(Boolean).join(' ')}>{children}</span>;
}

export function RuntimeBadge({ children, state }: { children: ReactNode; state: 'running' | 'idle' | 'unknown' | 'error' | 'action' }) {
  return <Badge tone={`runtime-badge runtime-${state}`}>{children}</Badge>;
}

export function Dialog(props: ComponentPropsWithRef<'dialog'>) {
  return <dialog {...props} />;
}

export function TaskCard({ selected, onSelect, meta, title, children }: {
  selected: boolean; onSelect: () => void; meta: string; title: string; children: ReactNode;
}) {
  return <Button className="card" aria-pressed={selected} onClick={onSelect}>
    <span className="muted">{meta}</span><strong>{title}</strong>{children}
  </Button>;
}
