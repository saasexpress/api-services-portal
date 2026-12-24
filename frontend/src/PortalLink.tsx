import { cloneElement, type MouseEvent, type ReactElement } from 'react';
import { useNavigate } from 'react-router-dom';

// Preserve the child control's styles, ref, keyboard behavior and menu handlers.
export default function PortalLink({
  href,
  children,
}: {
  href: string;
  children: ReactElement<{
    href?: string;
    onClick?: (event: MouseEvent<HTMLAnchorElement>) => void;
  }>;
}) {
  const navigate = useNavigate();
  return cloneElement(children, {
    href,
    onClick(event) {
      children.props.onClick?.(event);
      if (
        event.defaultPrevented ||
        event.button !== 0 ||
        event.metaKey ||
        event.altKey ||
        event.ctrlKey ||
        event.shiftKey ||
        event.currentTarget.target ||
        !href
      )
        return;
      const url = new URL(href, location.href);
      if (
        url.origin !== location.origin ||
        /^\/(admin|oauth2|ds|gw)\//.test(url.pathname)
      )
        return;
      event.preventDefault();
      navigate(url.pathname + url.search + url.hash);
    },
  });
}
