import DefaultTheme from 'vitepress/theme'
import type { Theme } from 'vitepress'
import CloudHome from './components/CloudHome.vue'
import E2eeFlowDiagram from './components/E2eeFlowDiagram.vue'
import QuickDeployTabs from './components/QuickDeployTabs.vue'
import ConsoleShowcase from './components/ConsoleShowcase.vue'
import './custom.css'

export default {
  extends: DefaultTheme,
  enhanceApp({ app }) {
    app.component('CloudHome', CloudHome)
    app.component('E2eeFlowDiagram', E2eeFlowDiagram)
    app.component('QuickDeployTabs', QuickDeployTabs)
    app.component('ConsoleShowcase', ConsoleShowcase)
  },
} satisfies Theme
