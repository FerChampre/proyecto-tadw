import { defineMessages } from "../i18n/messages";

/** Textos de `RouteError` (error inesperado al renderizar una ruta). */
export const routeErrorMessages = defineMessages({
  title: { en: "An unexpected error occurred.", es: "Ocurrió un error inesperado." },
  message: { en: "Reload the page or go back to home.", es: "Recargá la página o volvé al inicio." },
  reload: { en: "Reload", es: "Recargar" },
  home: { en: "Back to home", es: "Volver al inicio" },
});
