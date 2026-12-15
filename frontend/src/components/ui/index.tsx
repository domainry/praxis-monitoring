import * as DialogPrimitive from "@radix-ui/react-dialog";
import * as SelectPrimitive from "@radix-ui/react-select";
import { Check, ChevronDown, MoreHorizontal, PanelRightClose, X } from "lucide-react";
import { Children, Fragment, forwardRef, isValidElement, useCallback, useEffect, useMemo, useRef, useState, type ButtonHTMLAttributes, type ChangeEvent, type CSSProperties, type InputHTMLAttributes, type MouseEvent as ReactMouseEvent, type OptionHTMLAttributes, type ReactNode, type SelectHTMLAttributes, type TextareaHTMLAttributes } from "react";
import { createPortal } from "react-dom";

const EMPTY_SELECT_VALUE = "__pm_select_empty__";

interface SelectOptionItem {
  value: string;
  label: ReactNode;
  disabled?: boolean;
}

export interface SelectOptionProps {
  value: string;
  children: ReactNode;
  disabled?: boolean;
}

export function SelectOption(_props: SelectOptionProps): null {
  return null;
}

function collectOptions(children: ReactNode, out: SelectOptionItem[] = []): SelectOptionItem[] {
  Children.forEach(children, (child) => {
    if (!isValidElement(child)) return;
    if (child.type === Fragment) {
      collectOptions((child.props as { children?: ReactNode }).children, out);
      return;
    }
    if (child.type === SelectOption) {
      const props = child.props as SelectOptionProps;
      out.push({ value: String(props.value), label: props.children, disabled: props.disabled });
      return;
    }
    if (child.type === "option") {
      const props = child.props as OptionHTMLAttributes<HTMLOptionElement>;
      const rawValue = props.value != null ? String(props.value) : typeof props.children === "string" ? props.children : "";
      out.push({ value: rawValue, label: props.children, disabled: props.disabled });
    }
  });
  return out;
}

function encodeSelectValue(value: string): string {
  return value === "" ? EMPTY_SELECT_VALUE : value;
}

function decodeSelectValue(value: string): string {
  return value === EMPTY_SELECT_VALUE ? "" : value;
}

export const Button = forwardRef<HTMLButtonElement, ButtonHTMLAttributes<HTMLButtonElement> & { variant?: "primary" | "outline" | "ghost" | "danger"; unstyled?: boolean }>(
  ({ className = "", variant = "primary", unstyled = false, type = "button", ...props }, ref) => (
    <button
      ref={ref}
      type={type}
      className={unstyled ? className : `pm-button pm-button-${variant} ${className}`.trim()}
      {...props}
    />
  ),
);
Button.displayName = "Button";

export const Input = forwardRef<HTMLInputElement, InputHTMLAttributes<HTMLInputElement>>(({ className = "", ...props }, ref) => <input ref={ref} className={`pm-input ${className}`.trim()} {...props} />);
Input.displayName = "Input";

export const Textarea = forwardRef<HTMLTextAreaElement, TextareaHTMLAttributes<HTMLTextAreaElement>>(({ className = "", ...props }, ref) => <textarea ref={ref} className={`pm-textarea ${className}`.trim()} {...props} />);
Textarea.displayName = "Textarea";

type SelectProps = Omit<SelectHTMLAttributes<HTMLSelectElement>, "onChange" | "value" | "defaultValue"> & {
  value?: string;
  defaultValue?: string;
  placeholder?: string;
  onChange?: (event: ChangeEvent<HTMLSelectElement>) => void;
  onValueChange?: (value: string) => void;
};

export const Select = forwardRef<HTMLButtonElement, SelectProps>(
  ({ className = "", children, value, defaultValue, onChange, onValueChange, disabled, name, required, id, placeholder, "aria-label": ariaLabel, "aria-labelledby": ariaLabelledBy, "aria-describedby": ariaDescribedBy }, ref) => {
    const options = useMemo(() => collectOptions(children), [children]);
    const controlledValue = value !== undefined ? encodeSelectValue(String(value)) : undefined;
    const initialValue = defaultValue !== undefined ? encodeSelectValue(String(defaultValue)) : undefined;

    const handleValueChange = useCallback((encoded: string) => {
      const next = decodeSelectValue(encoded);
      onValueChange?.(next);
      if (onChange) {
        const target = { value: next, name: name ?? "" };
        onChange({ target, currentTarget: target } as ChangeEvent<HTMLSelectElement>);
      }
    }, [name, onChange, onValueChange]);

    return (
      <SelectPrimitive.Root
        value={controlledValue}
        defaultValue={initialValue}
        onValueChange={handleValueChange}
        disabled={disabled}
        name={name}
        required={required}
      >
        <SelectPrimitive.Trigger
          ref={ref}
          id={id}
          aria-label={ariaLabel}
          aria-labelledby={ariaLabelledBy}
          aria-describedby={ariaDescribedBy}
          className={`pm-input pm-select-trigger ${className}`.trim()}
        >
          <SelectPrimitive.Value placeholder={placeholder} />
          <SelectPrimitive.Icon asChild>
            <ChevronDown className="pm-select-chevron" aria-hidden="true" />
          </SelectPrimitive.Icon>
        </SelectPrimitive.Trigger>
        <SelectPrimitive.Portal>
          <SelectPrimitive.Content position="popper" sideOffset={4} className="pm-select-content">
            <SelectPrimitive.Viewport className="pm-select-viewport">
              {options.map((option) => (
                <SelectPrimitive.Item
                  key={option.value || EMPTY_SELECT_VALUE}
                  value={encodeSelectValue(option.value)}
                  disabled={option.disabled}
                  className="pm-select-item"
                >
                  <span className="pm-select-indicator">
                    <SelectPrimitive.ItemIndicator>
                      <Check aria-hidden="true" />
                    </SelectPrimitive.ItemIndicator>
                  </span>
                  <SelectPrimitive.ItemText>{option.label}</SelectPrimitive.ItemText>
                </SelectPrimitive.Item>
              ))}
            </SelectPrimitive.Viewport>
          </SelectPrimitive.Content>
        </SelectPrimitive.Portal>
      </SelectPrimitive.Root>
    );
  },
);
Select.displayName = "Select";

export function Dialog({ open, onOpenChange, title, description, children }: { open: boolean; onOpenChange(value: boolean): void; title: string; description: string; children: ReactNode }) {
  return <DialogPrimitive.Root open={open} onOpenChange={onOpenChange}>
    <DialogPrimitive.Portal>
      <DialogPrimitive.Overlay className="pm-overlay" />
      <DialogPrimitive.Content className="pm-dialog">
        <div className="pm-dialog-header"><div><DialogPrimitive.Title>{title}</DialogPrimitive.Title><DialogPrimitive.Description>{description}</DialogPrimitive.Description></div><DialogPrimitive.Close asChild><Button variant="ghost" className="pm-icon-button" aria-label="Close"><X /></Button></DialogPrimitive.Close></div>
        <div className="pm-dialog-content">{children}</div>
      </DialogPrimitive.Content>
    </DialogPrimitive.Portal>
  </DialogPrimitive.Root>;
}

let activeMonitoringInspectors = 0;

export function Drawer({ open, onOpenChange, title, collapseLabel = "Collapse", children }: { open: boolean; onOpenChange(value: boolean): void; title: string; collapseLabel?: string; children: ReactNode }) {
  const paneRef = useRef<HTMLElement>(null);
  const [resizing, setResizing] = useState(false);

  useEffect(() => {
    if (!open) return;
    activeMonitoringInspectors += 1;
    document.documentElement.dataset.praxisInspectorOpen = "true";
    function onKeyDown(event: KeyboardEvent) {
      if (event.key !== "Escape") return;
      if (document.querySelector('[role="dialog"], [role="alertdialog"]')) return;
      onOpenChange(false);
    }
    window.addEventListener("keydown", onKeyDown);
    return () => {
      window.removeEventListener("keydown", onKeyDown);
      activeMonitoringInspectors = Math.max(0, activeMonitoringInspectors - 1);
      if (activeMonitoringInspectors === 0) delete document.documentElement.dataset.praxisInspectorOpen;
    };
  }, [open, onOpenChange]);

  function startResize(event: ReactMouseEvent<HTMLDivElement>) {
    event.preventDefault();
    const startX = event.clientX;
    const startWidth = paneRef.current?.getBoundingClientRect().width || 460;
    setResizing(true);
    function onMouseMove(moveEvent: MouseEvent) {
      const next = Math.min(720, Math.max(340, Math.round(startWidth + (startX - moveEvent.clientX))));
      document.documentElement.style.setProperty("--praxis-inspector-width", `${next}px`);
    }
    function onMouseUp() {
      setResizing(false);
      window.removeEventListener("mousemove", onMouseMove);
      window.removeEventListener("mouseup", onMouseUp);
    }
    window.addEventListener("mousemove", onMouseMove);
    window.addEventListener("mouseup", onMouseUp);
  }

  function resetWidth() {
    document.documentElement.style.setProperty("--praxis-inspector-width", "460px");
  }

  if (!open || typeof document === "undefined") return null;

  return createPortal(
    <aside ref={paneRef} className="praxis-inspector-pane pm-inspector" role="complementary" aria-label={title}>
      <div
        className="praxis-inspector-resizer"
        role="separator"
        aria-orientation="vertical"
        data-resizing={resizing ? "true" : undefined}
        onMouseDown={startResize}
        onDoubleClick={resetWidth}
      />
      <div className="pm-dialog-header">
        <h2>{title}</h2>
        <button type="button" className="pm-collapse-btn" onClick={() => onOpenChange(false)} aria-label={collapseLabel}>
          <PanelRightClose aria-hidden="true" size={16} />
          <span>{collapseLabel}</span>
        </button>
      </div>
      {children}
    </aside>,
    document.body,
  );
}

export interface RowActionItem {
  key: string;
  label: string;
  onClick: () => void;
  disabled?: boolean;
  variant?: "default" | "primary" | "danger";
}

export function RowActions({ actions, moreLabel, maxInline = 3 }: { actions: RowActionItem[]; moreLabel: string; maxInline?: number }) {
  const [open, setOpen] = useState(false);
  const [menuStyle, setMenuStyle] = useState<CSSProperties>();
  const rootRef = useRef<HTMLDivElement>(null);
  const triggerRef = useRef<HTMLButtonElement>(null);
  const inline = actions.slice(0, maxInline);
  const overflow = actions.slice(maxInline);

  useEffect(() => {
    if (!open) return;
    function onPointerDown(event: MouseEvent) {
      if (rootRef.current && !rootRef.current.contains(event.target as Node)) setOpen(false);
    }
    function onKeyDown(event: KeyboardEvent) {
      if (event.key === "Escape") setOpen(false);
    }
    function onScroll() { setOpen(false); }
    document.addEventListener("mousedown", onPointerDown);
    document.addEventListener("keydown", onKeyDown);
    window.addEventListener("scroll", onScroll, true);
    return () => {
      document.removeEventListener("mousedown", onPointerDown);
      document.removeEventListener("keydown", onKeyDown);
      window.removeEventListener("scroll", onScroll, true);
    };
  }, [open]);

  function toggleMenu(event: ReactMouseEvent<HTMLButtonElement>) {
    event.stopPropagation();
    if (open) { setOpen(false); return; }
    const rect = triggerRef.current?.getBoundingClientRect();
    if (rect && (rect.width > 0 || rect.height > 0)) {
      setMenuStyle({ position: "fixed", top: rect.bottom + 4, right: Math.max(8, window.innerWidth - rect.right) });
    } else {
      setMenuStyle(undefined);
    }
    setOpen(true);
  }

  return (
    <div
      ref={rootRef}
      className="pm-row-actions"
      onClick={(event) => event.stopPropagation()}
      onKeyDown={(event) => { if (event.key === "Enter" || event.key === " ") event.stopPropagation(); }}
    >
      {inline.map((action) => (
        <button
          key={action.key}
          type="button"
          disabled={action.disabled}
          className={`pm-row-action-btn${action.variant && action.variant !== "default" ? ` pm-row-action-btn--${action.variant}` : ""}`}
          onClick={(event) => { event.stopPropagation(); action.onClick(); }}
        >
          {action.label}
        </button>
      ))}
      {overflow.length > 0 && (
        <div className="pm-row-actions-more">
          <button
            ref={triggerRef}
            type="button"
            className="pm-row-action-btn pm-row-action-btn--icon"
            aria-label={moreLabel}
            aria-haspopup="menu"
            aria-expanded={open}
            onClick={toggleMenu}
          >
            <MoreHorizontal aria-hidden="true" size={15} />
          </button>
          {open && (
            <div className="pm-row-actions-menu" role="menu" style={menuStyle}>
              {overflow.map((action) => (
                <button
                  key={action.key}
                  type="button"
                  role="menuitem"
                  disabled={action.disabled}
                  className={`pm-row-actions-item${action.variant === "danger" ? " pm-row-actions-item--danger" : ""}`}
                  onClick={(event) => { event.stopPropagation(); setOpen(false); action.onClick(); }}
                >
                  {action.label}
                </button>
              ))}
            </div>
          )}
        </div>
      )}
    </div>
  );
}
