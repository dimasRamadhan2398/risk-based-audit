<script setup lang="ts">
import { ref, watch, computed, onMounted, onBeforeUnmount, nextTick } from 'vue'
import { useRoute } from 'vue-router'
import type { NavigationMenuItem } from '@nuxt/ui'
import { useAuthStore } from '~/stores/auth'
import { useI18n } from '~/composables/useI18n'
import { triggerScrollReset } from '~/utils/scroll'
import { isViewerBlockedPath, isQaConsultingWritePath, isImportCenterPath } from '~/utils/viewerPolicy'
import MappedSourceDataBanner from '~/components/common/MappedSourceDataBanner.vue'

const route = useRoute()
const authStore = useAuthStore()
const { t, locale, setLocale } = useI18n()

const isMobileMenuOpen = ref(false)

let savedSidebarScrollTop = 0

const getSidebarContainer = (): HTMLElement | null => {
  if (typeof document === 'undefined') return null
  return (
    document.querySelector('.sidebar-scroll-container') ||
    document.querySelector('#main-sidebar-final [data-slot="body"]') ||
    document.querySelector('[id*="sidebar"] [data-slot="body"]')
  ) as HTMLElement | null
}

const updateSidebarScroll = () => {
  const el = getSidebarContainer()
  if (el) {
    savedSidebarScrollTop = el.scrollTop
  }
}

const restoreSidebarScroll = () => {
  if (savedSidebarScrollTop <= 0) return
  const el = getSidebarContainer()
  if (el && Math.abs(el.scrollTop - savedSidebarScrollTop) > 1) {
    el.scrollTop = savedSidebarScrollTop
  }
}

const handleSidebarClick = () => {
  updateSidebarScroll()
}

onMounted(() => {
  const el = getSidebarContainer()
  if (el) {
    el.addEventListener('scroll', updateSidebarScroll, { passive: true })
  }
})

onBeforeUnmount(() => {
  const el = getSidebarContainer()
  if (el) {
    el.removeEventListener('scroll', updateSidebarScroll)
  }
})

watch(() => route.fullPath, () => {
  isMobileMenuOpen.value = false
  updateSidebarScroll()
  triggerScrollReset()
  nextTick(() => {
    restoreSidebarScroll()
    requestAnimationFrame(restoreSidebarScroll)
    setTimeout(restoreSidebarScroll, 50)
    setTimeout(restoreSidebarScroll, 150)
  })
})

const openMobileMenu = () => {
  isMobileMenuOpen.value = true
}

const closeMobileMenu = () => {
  isMobileMenuOpen.value = false
}

// 1. Simpan data menu dalam variabel mentah (raw data)
const rawItems = computed<NavigationMenuItem[][]>(() => [[
  // 1. Dashboard
  {
    label: t('navigation.dashboard'),
    icon: 'i-lucide-layout-dashboard',
    to: '/dashboard'
  },

  // 2. Audit Charter
  {
    label: t('navigation.auditCharter'),
    icon: 'i-lucide-scroll-text',
    to: '/audit-charter'
  },

  // 3. Risk Profile & Audit Universe
  {
    label: t('navigation.riskProfileUniverse'),
    icon: 'i-lucide-shield-alert',
    type: 'trigger',
    children: [
      {
        label: t('navigation.corporateRiskProfile'),
        icon: 'i-lucide-users',
        to: '/risk-profile'
      },
      {
        label: t('navigation.riskAppetiteStatement'),
        icon: 'i-lucide-clipboard-check',
        to: '/risk-appetite'
      },
      {
        label: t('navigation.riskControlMatrix'),
        icon: 'i-lucide-grid',
        to: '/risk-profile/risk-control-matrix'
      },
      // {
      //   label: t('navigation.internalControlAssessment'),
      //   icon: 'i-lucide-shield-check',
      //   to: '/internal-control-assessment'
      // },
      {
        label: t('navigation.auditUniverse'),
        icon: 'i-lucide-globe',
        to: '/risk-profile/audit-universe'
      },
      {
        label: t('navigation.riskFactors'),
        icon: 'i-lucide-activity',
        to: '/risk-profile/risk-factors'
      },
      {
        label: t('navigation.auditPriority'),
        icon: 'i-lucide-list-ordered',
        to: '/risk-profile/audit-priority'
      },
    ]
  },

  // 4. Audit Planning
  {
    label: t('navigation.auditPlanning'),
    icon: 'i-lucide-calendar-days',
    type: 'trigger',
    children: [
      {
        label: t('navigation.strategicAuditPlan'),
        icon: 'i-lucide-target',
        type: 'trigger',
        children: [
          {
            label: t('navigation.strategicAuditPlan'),
            icon: 'i-lucide-layout-dashboard',
            to: '/strategic-audit-plan'
          },
          {
            label: t('navigation.importStrategicAuditPlan'),
            icon: 'i-lucide-upload',
            to: '/strategic-audit-plan/upload'
          }
        ]
      },
      {
        label: t('navigation.internalAuditPerformance'),
        icon: 'i-lucide-trending-up',
        type: 'trigger',
        children: [
          {
            label: t('navigation.internalAuditPerformance'),
            icon: 'i-lucide-layout-dashboard',
            to: '/kpi-performance'
          },
          {
            label: t('navigation.importPerformanceReport'),
            icon: 'i-lucide-upload',
            to: '/kpi-performance/upload'
          }
        ]
      },
      {
        label: t('navigation.annualAuditPlan'),
        icon: 'i-lucide-calendar',
        type: 'trigger',
        children: [
          {
            label: t('navigation.createAnnualAuditPlan'),
            icon: 'i-lucide-layout-dashboard',
            to: '/annual-audit'
          },
          {
            label: t('navigation.importAnnualAuditPlan'),
            icon: 'i-lucide-upload',
            to: '/annual-audit/upload'
          }
        ]
      },
      {
        label: t('navigation.auditActivityPlan'),
        icon: 'i-lucide-clipboard-list',
        type: 'trigger',
        children: [
          {
            label: t('navigation.createAuditActivityPlan'),
            icon: 'i-lucide-layout-dashboard',
            to: '/audit-activity-plan'
          },
          {
            label: t('navigation.importAuditActivityPlan'),
            icon: 'i-lucide-upload',
            to: '/audit-activity-plan/upload'
          }
        ]
      },
      {
        label: t('navigation.assignmentLetter'),
        icon: 'i-lucide-file-signature',
        type: 'trigger',
        children: [
          {
            label: t('navigation.createAssignmentLetter'),
            icon: 'i-lucide-layout-dashboard',
            to: '/assignment-letter'
          },
          {
            label: t('navigation.importAssignmentLetter'),
            icon: 'i-lucide-upload',
            to: '/assignment-letter/upload'
          },
          {
            label: t('navigation.auditExecutionStatus'),
            icon: 'i-lucide-check-circle-2',
            to: '/audit-execution-status'
          }
        ]
      },
      {
        label: t('navigation.auditFieldwork'),
        icon: 'i-lucide-briefcase',
        to: '/audit-fieldwork'
      },
      {
        label: t('navigation.workingPaper'),
        icon: 'i-lucide-file-text',
        type: 'trigger',
        children: [
          {
            label: t('navigation.createWorkingPaper'),
            icon: 'i-lucide-file-plus',
            to: '/working-paper'
          },
          {
            label: t('navigation.importWorkingPaper'),
            icon: 'i-lucide-upload',
            to: '/working-paper/upload'
          }
        ]
      },
    ]
  },

  // 5. Audit Result Report
  {
    label: t('navigation.auditResultReport'),
    icon: 'i-lucide-file-check-2',
    type: 'trigger',
    children: [
      {
        label: t('navigation.resultReportsLha'),
        icon: 'i-lucide-list',
        to: '/audit-result-report'
      },
      {
        label: t('navigation.importLhaDocument'),
        icon: 'i-lucide-upload',
        to: '/audit-result-report/upload'
      },
      {
        label: t('navigation.executiveSummaryIndividual'),
        icon: 'i-lucide-presentation',
        type: 'trigger',
        children: [
          {
            label: t('navigation.createExecutiveSummary'),
            icon: 'i-lucide-layout-dashboard',
            to: '/executive-summary',
            exact: true
          },
          {
            label: t('navigation.importExecutiveSummary'),
            icon: 'i-lucide-upload',
            to: '/executive-summary/upload',
            exact: true
          }
        ]
      },
      {
        label: t('navigation.executiveSummaryCompilation'),
        icon: 'i-lucide-file-text',
        type: 'trigger',
        children: [
          {
            label: t('navigation.createExecutiveSummaryCompilation'),
            icon: 'i-lucide-presentation',
            to: '/executive-summary-compilation',
            exact: true
          },
          {
            label: t('navigation.importExecutiveSummaryCompilation'),
            icon: 'i-lucide-upload',
            to: '/executive-summary-compilation/upload',
            exact: true
          }
        ]
      },
      {
        label: t('navigation.actionTakenReport'),
        icon: 'i-lucide-clipboard-check',
        to: '/action-taken-report'
      },
      {
        label: t('navigation.clientSatisfactionSurvey'),
        icon: 'i-lucide-smile',
        to: '/audit-result-report/satisfaction-survey'
      }
    ]
  },

  // 6. Consulting Service
  {
    label: t('navigation.consultingService'),
    icon: 'i-lucide-messages-square',
    type: 'trigger',
    children: [
      {
        label: t('navigation.consultingServiceDashboard'),
        icon: 'i-lucide-layout-dashboard',
        to: '/consulting-service'
      },
      {
        label: t('navigation.importConsultingDocument'),
        icon: 'i-lucide-upload',
        to: '/consulting-service/upload'
      }
    ]
  },

  // 7. Quality Assurance Review
  {
    label: t('navigation.qualityAssuranceReview'),
    icon: 'i-lucide-shield-check',
    type: 'trigger',
    children: [
      {
        label: t('navigation.qualityAssuranceDashboard'),
        icon: 'i-lucide-layout-dashboard',
        to: '/quality-assurance'
      },
      {
        label: t('navigation.importPeriodicSelfAssessment'),
        icon: 'i-lucide-upload',
        to: '/quality-assurance/import-periodic-self-assessment'
      },
      {
        label: t('navigation.importSaiv'),
        icon: 'i-lucide-upload',
        to: '/quality-assurance/import-saiv'
      },
      {
        label: t('navigation.importQarReport'),
        icon: 'i-lucide-upload',
        to: '/quality-assurance/import'
      },
      {
        label: t('navigation.importIacm'),
        icon: 'i-lucide-upload',
        to: '/quality-assurance/import-iacm'
      }
    ]
  },

  // 8. Analytics
  {
    label: t('navigation.analytics'),
    icon: 'i-lucide-pie-chart',
    type: 'trigger',
    children: [
      {
        label: t('analytics.title'),
        icon: 'i-lucide-layout-dashboard',
        to: '/analytics'
      },
      {
        label: 'AI Insights',
        icon: 'i-heroicons-cpu-chip',
        type: 'trigger',
        children: [
          {
            label: t('navigation.riskScoringPrediction'),
            icon: 'i-lucide-binary',
            to: '/analytics/ai/risk-scoring'
          },
          {
            label: t('navigation.anomalyDetection'),
            icon: 'i-lucide-shield-alert',
            to: '/analytics/ai/anomaly-detection'
          },
          {
            label: t('navigation.nlpAnalysis'),
            icon: 'i-lucide-file-search',
            to: '/analytics/ai/nlp' 
          },
          {
            label: t('navigation.kpiForecast'),
            icon: 'i-lucide-chart-line',
            to: '/analytics/ai/kpi-forecast'
          },
        ]
      },
      {
        label: 'CAATT Insight',
        icon: 'i-heroicons-chart-bar',
        type: 'trigger',
        children: [
          {
            label: t('navigation.caattFullPopulation'),
            icon: 'i-lucide-check-check',
            to: '/analytics/caatt/full-population'
          },
          {
            label: t('navigation.caattDuplicateGap'),
            icon: 'i-lucide-copy-x',
            to: '/analytics/caatt/duplicate-gap'
          },
          {
            label: t('navigation.caattBenford'),
            icon: 'i-lucide-calculator',
            to: '/analytics/caatt/benford'
          },
          {
            label: t('navigation.caattStratification'),
            icon: 'i-lucide-layers',
            to: '/analytics/caatt/stratification'
          },
          {
            label: t('navigation.caattReconciliation'),
            icon: 'i-lucide-git-compare',
            to: '/analytics/caatt/reconciliation'
          },
          {
            label: t('navigation.caattPolicy'),
            icon: 'i-lucide-alert-triangle',
            to: '/analytics/caatt/policy'
          },
          {
            label: t('navigation.caattDataQuality'),
            icon: 'i-lucide-gauge',
            to: '/analytics/caatt/data-quality'
          }
        ]
      },
    ]
  },

  // Master Data
  {
    label: t('navigation.masterData'),
    icon: 'i-lucide-database',
    type: 'trigger',
    children: [
      {
        label: t('navigation.company'),
        icon: 'i-lucide-building',
        to: '/master/company'
      },
      {
        label: t('navigation.department'),
        icon: 'i-lucide-building-2',
        to: '/master/department'
      },
      {
        label: t('navigation.jobRole'),
        icon: 'i-lucide-briefcase',
        to: '/master/job-role'
      },
      {
        label: t('navigation.location'),
        icon: 'i-lucide-map-pin',
        to: '/master/location'
      },
      {
        label: t('navigation.region'),
        icon: 'i-lucide-globe',
        to: '/master/region'
      },
      {
        label: t('navigation.employeeManagement'),
        icon: 'i-lucide-users-round',
        to: '/master/employee'
      }
    ]
  },

  // Import Center
  {
    label: t('navigation.importCenter'),
    icon: 'i-lucide-file-spreadsheet',
    to: '/import-center'
  },

  // // Settings
  // {
  //   label: t('navigation.settings'),
  //   icon: 'i-lucide-settings',
  //   to: '/settings',
  //   children: [
  //     {
  //       label: t('navigation.generalSettings'),
  //       icon: 'i-lucide-sliders',
  //       to: '/settings'
  //     },
  //     {
  //       label: t('navigation.security2fa'),
  //       icon: 'i-lucide-shield-check',
  //       to: '/settings/mfa'
  //     },
  //     {
  //       label: t('navigation.trustedDevices'),
  //       icon: 'i-lucide-laptop',
  //       to: '/settings/devices'
  //     }
  //   ]
  // }
]])

const searchQuery = ref('')
const { isAdmin, canManageAudits, isAuditorView, isViewer, canWriteQaConsulting, canReadInternalControl, canImportData } = useRbac()

// Pre-collected set of all explicit menu paths to avoid prefix matching when navigating to a registered menu route
// A nav item's `to` may be a path string or a route-location object; both must
// reduce to the same "path?query" form the matching logic below compares against.
const toPathString = (to?: unknown): string => {
  if (typeof to === 'string') return to
  if (!to || typeof to !== 'object') return ''
  const loc = to as { path?: string, query?: Record<string, unknown> }
  if (!loc.path) return ''
  const entries = Object.entries(loc.query ?? {})
    .filter(([, value]) => value !== undefined && value !== null)
    .map(([key, value]) => [key, String(value)] as [string, string])
  return entries.length ? `${loc.path}?${new URLSearchParams(entries).toString()}` : loc.path
}

const allMenuPaths = computed(() => {
  const paths = new Set<string>()
  const extractPaths = (menuItems: NavigationMenuItem[]) => {
    for (const item of menuItems) {
      const target = toPathString(item.to)
      if (target) {
        const [base] = target.split('?')
        if (base) {
          paths.add(base.replace(/\/$/, '') || '/')
        }
      }
      if (item.children) {
        extractPaths(item.children)
      }
    }
  }
  rawItems.value.forEach(group => extractPaths(group))
  return paths
})

const isPathActive = (to?: unknown): boolean => {
  const targetPath = toPathString(to)
  if (!targetPath) return false

  // Handle explicit query parameter matching (e.g. ?tab=priority or ?tab=xgboost)
  if (targetPath.includes('?')) {
    const [targetBase, targetQueryStr] = targetPath.split('?')
    const currentBase = route.path.replace(/\/$/, '') || '/'
    const normTargetBase = (targetBase || '').replace(/\/$/, '') || '/'

    if (currentBase !== normTargetBase) return false

    const targetParams = new URLSearchParams(targetQueryStr)
    for (const [key, value] of targetParams.entries()) {
      if (route.query[key] !== value) {
        return false
      }
    }
    return true
  }

  // If target path does not specify query params, but route has a tab query, do not activate
  if (route.query.tab) {
    return false
  }

  const currentPath = route.path.replace(/\/$/, '') || '/'
  const targetBase = targetPath.replace(/\/$/, '') || '/'

  // Exact path match
  if (currentPath === targetBase) {
    return true
  }

  // Fallback prefix match ONLY for unlisted subroutes (e.g., dynamic detail views)
  if (!allMenuPaths.value.has(currentPath) && currentPath.startsWith(targetBase + '/')) {
    return true
  }

  return false
}

const checkItemActive = (item: NavigationMenuItem): boolean => {
  if (isPathActive(item.to)) return true
  if (item.children && item.children.length > 0) {
    return item.children.some(checkItemActive)
  }
  return false
}

const processMenuItem = (item: NavigationMenuItem, q: string): NavigationMenuItem | null => {
  // VIEWER read-only policy: no master data, no import/upload screens
  if (isViewer.value && typeof item.to === 'string' && isViewerBlockedPath(item.to)) return null
  if (!canImportData.value && typeof item.to === 'string' && isImportCenterPath(item.to)) return null
  if (!canWriteQaConsulting.value && typeof item.to === 'string' && isQaConsultingWritePath(item.to)) return null
  if (isViewer.value && item.type === 'trigger' && item.label === t('navigation.masterData')) return null

  // Internal Control Assessment: hidden for roles with no read access (plan 9.1)
  if (item.to === '/internal-control-assessment' && !canReadInternalControl.value) return null

  // Master data permission check
  if (item.to === '/master/employee' && !isAdmin.value && !canManageAudits.value) {
    return null
  }

  // Auditor role restrictions based on ROLE_BASED_UI_DESIGN_GUIDE.md & permission.vue matrix:
  if (isAuditorView.value) {
    // Row 5-2: Import Annual Audit Plan = NONE
    if (item.to === '/annual-audit/upload') return null
    // Row 6-2: Import Audit Activity Plan = NONE
    if (item.to === '/audit-activity-plan/upload') return null
    // Row 7-2: Import Assignment Letter = NONE
    if (item.to === '/assignment-letter/upload') return null
    // Row 15: Settings & User Management = NONE
    if (typeof item.to === 'string' && item.to.startsWith('/settings')) return null
  }

  let processedChildren: NavigationMenuItem[] | undefined = undefined
  if (item.children && item.children.length > 0) {
    const list = item.children
      .map(child => processMenuItem(child, q))
      .filter((c): c is NavigationMenuItem => c !== null)
    if (list.length > 0) {
      processedChildren = list
    }
  }

  const labelMatches = !q || (item.label?.toLowerCase() || '').includes(q)
  const hasMatchingChildren = Boolean(processedChildren && processedChildren.length > 0)

  if (q && !labelMatches && !hasMatchingChildren) {
    return null
  }

  const isCurrentActive = isPathActive(item.to)
  const hasActiveChild = Boolean(
    processedChildren?.some(child => child.active || (child.children && child.children.some(checkItemActive)))
  )

  return {
    ...item,
    children: processedChildren,
    active: isCurrentActive || hasActiveChild,
    defaultOpen: hasActiveChild || Boolean(item.defaultOpen) || (Boolean(q) && hasMatchingChildren)
  }
}

// 2. Gunakan Computed agar menu bereaksi secara rekursif saat pindah halaman dan pencarian
const items = computed<NavigationMenuItem[][]>(() => {
  const q = searchQuery.value.toLowerCase().trim()
  return rawItems.value.map((group) => {
    return group
      .map(item => processMenuItem(item, q))
      .filter((item): item is NavigationMenuItem => item !== null)
  })
})

const userDropdownItems = computed(() => [
  [
    {
      label: authStore.getUser?.fullName || 'User',
      slot: 'account',
      disabled: true
    }
  ],
  [
    {
      label: t('navigation.userMenu.settings'),
      icon: 'i-lucide-settings',
      to: '/settings'
    }
  ],
  [
    {
      label: t('navigation.userMenu.logout'),
      icon: 'i-lucide-log-out',
      onSelect: async () => {
        await authStore.logout()
      }
    }
  ]
])
</script>

<template>
  <UDashboardGroup storage="local">
    <UDashboardSidebar
      id="main-sidebar-final"
      collapsible
      resizable
      :min-size="21"
      :default-size="21"
      :max-size="35"
      :collapsed-size="0"
      :ui="{ body: 'sidebar-scroll-container' }"
      @click="handleSidebarClick"
    >
      <template #header="{ collapsed }">
        <Logo
          v-if="!collapsed"
          class="h-7 w-auto shrink-0"
          hide-subtitle
          text-class="text-xl"
        />
        <Logo
          v-else
          icon-only
          class="h-6 w-auto mx-auto"
        />
        <UTooltip
          :text="collapsed ? (locale === 'id' ? 'Perluas sidebar' : 'Expand sidebar') : (locale === 'id' ? 'Ciutkan sidebar' : 'Collapse sidebar')"
          :content="{ side: collapsed ? 'right' : 'bottom' }"
        >
          <UDashboardSidebarCollapse variant="subtle" />
        </UTooltip>
      </template>

      <template #default="{ collapsed }">
        <div class="flex flex-col gap-3">
          <UInput
            v-if="!collapsed"
            v-model="searchQuery"
            :placeholder="t('navigation.searchPlaceholder')"
            icon="i-lucide-search"
            color="primary"
            variant="outline"
            class="w-full"
          />

          <UNavigationMenu
            :collapsed="collapsed"
            :items="items[0]"
            :tooltip="true"
            :popover="{ mode: 'click' }"
            orientation="vertical"
            class="w-full"
            :ui="{
              childList: 'ps-3 border-l border-[var(--border-main)] ml-2.5 my-0.5 space-y-0.5'
            }"
          >
            <template #item-content="{ item }">
              <div class="p-2 min-w-[260px] max-w-[340px] max-h-[75vh] overflow-y-auto space-y-2">
                <!-- Header: Feature Title -->
                <div class="px-2 py-1.5 border-b border-[var(--border-main)] flex items-center gap-2">
                  <UIcon v-if="item.icon" :name="item.icon" class="size-4.5 text-primary shrink-0" />
                  <span class="font-bold text-xs uppercase tracking-wider text-[var(--text-main)] truncate">
                    {{ item.label }}
                  </span>
                </div>

                <!-- Sub-items list -->
                <div class="space-y-1">
                  <template v-for="(child, childIdx) in item.children" :key="childIdx">
                    <!-- If child has subchildren (nested group, e.g. Strategic Audit Plan, Working Paper, AI Insights, CAATT Insight) -->
                    <div v-if="child.children && child.children.length > 0" class="pt-1.5 first:pt-0">
                      <div class="px-2 py-1 text-[11px] font-semibold text-[var(--text-muted)] flex items-center gap-1.5 uppercase tracking-wider">
                        <UIcon v-if="child.icon" :name="child.icon" class="size-3.5 shrink-0" />
                        <span class="truncate">{{ child.label }}</span>
                      </div>
                      <div class="ml-2 pl-2 border-l border-[var(--border-main)] space-y-0.5 mt-0.5">
                        <NuxtLink
                          v-for="(subChild, subIdx) in child.children"
                          :key="subIdx"
                          :to="subChild.to"
                          class="flex items-center gap-2 px-2 py-1.5 rounded-lg text-xs font-medium text-[var(--text-main)] hover:bg-[var(--bg-surface)] hover:text-primary transition-colors duration-150"
                          :class="{ 'bg-primary/10 text-primary font-bold': isPathActive(subChild.to) }"
                        >
                          <UIcon v-if="subChild.icon" :name="subChild.icon" class="size-3.5 shrink-0 text-[var(--text-muted)]" />
                          <span class="truncate">{{ subChild.label }}</span>
                        </NuxtLink>
                      </div>
                    </div>

                    <!-- If direct link (e.g. Corporate Risk Profile, Company, Data Analytics Center, etc.) -->
                    <NuxtLink
                      v-else-if="child.to"
                      :to="child.to"
                      class="flex items-center gap-2 px-2.5 py-1.5 rounded-lg text-xs font-medium text-[var(--text-main)] hover:bg-[var(--bg-surface)] hover:text-primary transition-colors duration-150"
                      :class="{ 'bg-primary/10 text-primary font-bold': isPathActive(child.to) }"
                    >
                      <UIcon v-if="child.icon" :name="child.icon" class="size-4 shrink-0 text-[var(--text-muted)]" />
                      <span class="truncate">{{ child.label }}</span>
                    </NuxtLink>
                  </template>
                </div>
              </div>
            </template>
          </UNavigationMenu>
        </div>

        <UNavigationMenu
          v-if="items[1]"
          :collapsed="collapsed"
          :items="items[1]"
          :tooltip="true"
          :popover="{ mode: 'click' }"
          orientation="vertical"
          class="mt-auto pt-3 border-t border-[var(--border-main)]"
        />
      </template>
    </UDashboardSidebar>

    <UDashboardPanel id="main-panel">
      <template #header>
        <div class="flex items-center justify-between px-3 sm:px-6 py-2.5 sm:py-4 border-b border-[var(--border-main)] bg-[var(--bg-main)] gap-2 sm:gap-3">
          <div class="flex items-center gap-2 sm:gap-3 min-w-0">
            <UButton
              icon="i-lucide-menu"
              color="neutral"
              variant="ghost"
              class="lg:hidden shrink-0"
              @click="openMobileMenu"
            />
            <Logo class="shrink-0" text-class="text-base sm:text-xl" />
          </div>
          <div class="flex items-center gap-1.5 sm:gap-3 shrink-0">
            <!-- Language Switcher Toggle (Desktop) -->
            <div class="hidden sm:flex items-center gap-0.5 sm:gap-1 bg-[var(--bg-surface)] p-0.5 sm:p-1 rounded-xl border border-[var(--border-main)] shadow-xs">
              <button
                type="button"
                class="px-1.5 sm:px-2 py-0.5 text-xs font-bold rounded-lg transition-all duration-200 flex items-center gap-1"
                :class="locale === 'id' ? 'bg-primary-500 text-white shadow-xs' : 'text-[var(--text-muted)] hover:text-[var(--text-main)]'"
                @click="setLocale('id')"
              >
                <span>ID</span>
              </button>
              <button
                type="button"
                class="px-1.5 sm:px-2 py-0.5 text-xs font-bold rounded-lg transition-all duration-200 flex items-center gap-1"
                :class="locale === 'en' ? 'bg-primary-500 text-white shadow-xs' : 'text-[var(--text-muted)] hover:text-[var(--text-main)]'"
                @click="setLocale('en')"
              >
                <span>EN</span>
              </button>
            </div>
            <UColorModeButton class="hidden sm:inline-flex" />
            <UButton
              v-if="!authStore.isLoggedIn"
              to="/auth/login"
              color="primary"
              variant="solid"
              size="sm"
            >
              {{ t('auth.login.button') }}
            </UButton>
            <UDropdownMenu
              v-else
              :items="userDropdownItems"
            >
              <UAvatar
                :src="authStore.getUser?.avatarUrl || undefined"
                :alt="authStore.getUser?.fullName || 'User'"
                size="md"
              />

              <template #account-item="{ item }">
                <div class="text-left">
                  <p class="text-sm font-medium text-gray-900 truncate">
                    {{ item.label }}
                  </p>
                  <p class="text-md text-gray-500 truncate">
                    {{ authStore.getUser?.email }}
                  </p>
                </div>
              </template>
            </UDropdownMenu>
          </div>
        </div>
      </template>
      <template #body>
        <div class="min-h-screen bg-[var(--bg-main)] w-full min-w-0 overflow-x-clip transition-colors duration-300">
          <div
            v-if="authStore.isNewDevice"
            class="max-w-7xl mx-auto p-4 pb-0"
          >
            <UAlert
              icon="i-lucide-alert-triangle"
              color="warning"
              variant="solid"
              :title="t('navigation.securityWarningTitle')"
              :description="t('navigation.securityWarningDesc')"
              :closable="true"
              @close="authStore.isNewDevice = false"
            />
          </div>
          <UMain class="w-full max-w-7xl mx-auto min-w-0">
            <MappedSourceDataBanner />
            <slot />
          </UMain>
        </div>
      </template>
    </UDashboardPanel>

    <!-- Mobile Navigation Slideover -->
    <USlideover
      v-model:open="isMobileMenuOpen"
      side="left"
      :ui="{ content: 'w-72 sm:w-80 max-w-[85vw]' }"
    >
      <template #content>
        <div class="flex flex-col h-full bg-[var(--bg-main)] border-r border-[var(--border-main)] overflow-y-auto">
          <div class="flex items-center justify-between p-4 border-b border-[var(--border-main)] shrink-0">
            <Logo class="shrink-0" text-class="text-lg sm:text-xl" />
            <UButton
              icon="i-lucide-x"
              color="neutral"
              variant="ghost"
              size="sm"
              @click="closeMobileMenu"
            />
          </div>
          <!-- Mobile search input -->
          <div class="p-3 border-b border-[var(--border-main)] shrink-0">
            <UInput
              v-model="searchQuery"
              :placeholder="t('navigation.searchPlaceholder')"
              icon="i-lucide-search"
              color="primary"
              variant="outline"
              class="w-full"
            />
          </div>
          <div class="flex-1 p-3 space-y-4 overflow-y-auto">
            <UNavigationMenu
              :items="items[0]"
              orientation="vertical"
              class="w-full"
              :ui="{
                childList: 'ps-3 border-l border-[var(--border-main)] ml-2.5 my-0.5 space-y-0.5'
              }"
            />
          </div>
          <div v-if="items[1]" class="p-3 border-t border-[var(--border-main)] shrink-0">
            <UNavigationMenu
              :items="items[1]"
              orientation="vertical"
              class="w-full"
            />
          </div>

          <!-- Mobile Drawer Footer: Language Switcher & Dark Mode Toggle -->
          <div class="p-3 border-t border-[var(--border-main)] shrink-0 flex items-center justify-between gap-3 bg-[var(--bg-surface)]">
            <!-- Language Switcher Toggle -->
            <div class="flex items-center gap-1 bg-[var(--bg-main)] p-1 rounded-xl border border-[var(--border-main)] shadow-xs">
              <button
                type="button"
                class="px-2.5 py-1 text-xs font-bold rounded-lg transition-all duration-200 flex items-center gap-1"
                :class="locale === 'id' ? 'bg-primary-500 text-white shadow-xs' : 'text-[var(--text-muted)] hover:text-[var(--text-main)]'"
                @click="setLocale('id')"
              >
                <span>ID</span>
              </button>
              <button
                type="button"
                class="px-2.5 py-1 text-xs font-bold rounded-lg transition-all duration-200 flex items-center gap-1"
                :class="locale === 'en' ? 'bg-primary-500 text-white shadow-xs' : 'text-[var(--text-muted)] hover:text-[var(--text-main)]'"
                @click="setLocale('en')"
              >
                <span>EN</span>
              </button>
            </div>

            <!-- Theme Toggle -->
            <div class="flex items-center gap-2">
              <span class="text-xs font-medium text-[var(--text-muted)]">
                {{ locale === 'id' ? 'Tema' : 'Theme' }}
              </span>
              <UColorModeButton />
            </div>
          </div>
        </div>
      </template>
    </USlideover>
  </UDashboardGroup>
</template>
