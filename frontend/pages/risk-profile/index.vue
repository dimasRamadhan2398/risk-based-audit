<template>
  <div>
    <RiskHeatMap />
  </div>

</template>

<script setup>
import RiskHeatMap from '~/components/risk-profile/RiskHeatMap.vue';

definePageMeta({
  middleware: 'auth'
})
</script>
