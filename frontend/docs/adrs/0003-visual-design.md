# 3. Use Chakra UI 2 with BC Sans and the provincial identity

Accepted on 2026-12-24.

The signed-in Portal has interdependent forms, focus-managed dialogs, popovers, tabs and menus. Use @chakra-ui/react 2 and @chakra-ui/theme-tools for those controls and the shared colour and variant definitions. We ported the version 1 form properties and radio hooks. Chakra 2 supports React 18 and avoids the type expansion failures seen in the old polymorphic component declarations. @emotion/react and @emotion/styled implement the styling system. framer-motion supplies Chakra's transitions and focus-aware overlays.

Use @bcgov/bc-sans 2.1.2 and the BC Sans family, bundled with the site. The white brand bar, title divider and navigation follow the SDX brochure. The [positive BC identifier](https://github.com/bcgov/aps-devops/blob/8e5454104c85b38055b7d0394db06846df29f77c/sdx/brochure-ui/public/bcid-logo-positive.png) is a provincial brand asset. Keep its government attribution and usage restrictions. Use CSS modules for the shell and landing page. Use react-icons for established action icons.

Introducing the brochure's separate design system alongside Chakra would duplicate theming and change control behavior. Keep one interactive component library during the migration. Preserve accessible names and test selectors when updating the visual design.
