<template>
  <div>
    <select v-model="currentComponent">
      <option value="login">A</option>
      <!--<option value="ComponentB">B</option>-->
      <!--<option value="ComponentC">C</option>-->
    </select>

    <component :is="currentComponent" />
  </div>
</template>

<script>
import login from './components/Login.vue'
//import ComponentB from './components/ComponentB.vue'
//import ComponentC from './components/ComponentC.vue'

export default {
  components: {
    login,
  //  ComponentB,
  //  ComponentC,
  },
  data() {
    return {
      currentComponent: 'Login', // or 'ComponentB', 'ComponentC'
    }
  }
}
</script>
