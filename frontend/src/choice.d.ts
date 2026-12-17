import "react";

export interface Choice {
  value: string;
  label: string;
  detail?: string;
  parent?: string;
  meta?: Record<string, string>;
}

export type ChoiceSource = (signal: AbortSignal, parent?: string) => Promise<Choice[]>;

declare module "react" {
  namespace JSX {
    interface IntrinsicElements {
      "praxis-tip": { label: string; text: string; "description-id"?: string };
      "praxis-date": {
        config: {
          mode: "month" | "datetime-local";
          label?: string;
          value?: string;
          id?: string;
          name?: string;
          min?: string;
          max?: string;
          required?: boolean;
          disabled?: boolean;
          onPick?: (next: string) => void;
        };
      };
      "praxis-choice": {
        config: {
          label: string;
          value: string;
          onPick(value: string, item?: Choice): void;
          options?: Choice[];
          load?: ChoiceSource;
          parent?: string;
          displayValue?: string;
          emptyText?: string;
          placeholder?: string;
          custom?: boolean;
          disabled?: boolean;
          required?: boolean;
          inputId?: string;
        };
      };
    }
  }
}
