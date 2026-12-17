<template>
  <div />
</template>

<script setup lang="ts">
// AOI approvals live in the working paper (AOI & RCA step). This keeps old links and bookmarks working.
definePageMeta({ middleware: 'auth', redirect: '/working-paper?step=f04' })
</script>
