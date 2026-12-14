import * as DialogPrimitive from "@radix-ui/react-dialog";
import * as SelectPrimitive from "@radix-ui/react-select";
import { Check, ChevronDown, X } from "lucide-react";
import { Children, Fragment, forwardRef, isValidElement, useCallback, useMemo, type ButtonHTMLAttributes, type ChangeEvent, type InputHTMLAttributes, type OptionHTMLAttributes, type ReactNode, type SelectHTMLAttributes, type TextareaHTMLAttributes } from "react";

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
        {children}
      </DialogPrimitive.Content>
    </DialogPrimitive.Portal>
  </DialogPrimitive.Root>;
}

export function Drawer({ open, onOpenChange, title, children }: { open: boolean; onOpenChange(value: boolean): void; title: string; children: ReactNode }) {
  return <DialogPrimitive.Root open={open} onOpenChange={onOpenChange}>
    <DialogPrimitive.Portal>
      <DialogPrimitive.Overlay className="pm-overlay" />
      <DialogPrimitive.Content className="pm-drawer">
        <div className="pm-dialog-header"><DialogPrimitive.Title>{title}</DialogPrimitive.Title><DialogPrimitive.Close asChild><Button variant="ghost" className="pm-icon-button" aria-label="Close"><X /></Button></DialogPrimitive.Close></div>
        {children}
      </DialogPrimitive.Content>
    </DialogPrimitive.Portal>
  </DialogPrimitive.Root>;
}
