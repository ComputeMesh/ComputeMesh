import DefaultTheme from "vitepress/theme";
import Video from "./Video.vue";
import "./custom.css";
export default { extends: DefaultTheme, enhanceApp: ({ app }) => app.component("Video", Video) };
