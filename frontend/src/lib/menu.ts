export interface MenuItem {
  label: string;
  icon?: string;
  title?: string;
  danger?: boolean;
  disabled?: boolean;
  onSelect: () => void;
}
