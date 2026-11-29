export interface SectionProps {
  title: string;
  open: boolean;
  onToggle: () => void;
  children?: any;
}

export function Section(props: SectionProps) {
  return (
    <section class="inspector-section" data-open={props.open ? "true" : "false"}>
      <div class="section-head">
        <button class="section-toggle" type="button" aria-expanded={props.open} onClick={props.onToggle}>
          <Icon name="lucide:chevron-down" />
          <span class="section-title">{props.title}</span>
        </button>
      </div>
      <div class="section-body">{props.children}</div>
    </section>
  );
}
