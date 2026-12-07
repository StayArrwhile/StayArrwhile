// A small viewer for the D2 reference screens (docs/design/reference/*.dc.html),
// written in phase 9 to review the screens against the build without the
// design canvas. It reads a screen's <x-dc> markup and its renderVals()
// script and renders them: {{path}} holes, <sc-for list as>, <sc-if
// value>, <helmet> and on* handlers that call setState. It is a review aid,
// not the design tool's runtime: it only knows what these 21 files use.
;(function () {
  'use strict'

  class DCLogic {
    constructor(render) {
      this.state = {}
      this._render = render
    }
    setState(patch) {
      this.state = Object.assign({}, this.state, patch)
      this._render()
    }
  }

  const HOLE = /\{\{\s*([^}]+?)\s*\}\}/g

  function lookup(scope, path) {
    let v = scope
    for (const part of path.split('.')) {
      if (v == null) return undefined
      v = v[part]
    }
    return v
  }

  function resolve(scopes, path) {
    const head = path.split('.')[0]
    for (let i = scopes.length - 1; i >= 0; i--) {
      if (scopes[i] && Object.prototype.hasOwnProperty.call(scopes[i], head)) return lookup(scopes[i], path)
    }
    return undefined
  }

  function single(text) {
    const m = /^\s*\{\{\s*([^}]+?)\s*\}\}\s*$/.exec(text)
    return m ? m[1] : null
  }

  function fill(text, scopes) {
    return text.replace(HOLE, (_, p) => {
      const v = resolve(scopes, p)
      return v == null ? '' : String(v)
    })
  }

  function renderNodes(src, out, scopes, head) {
    for (const node of Array.from(src.childNodes)) {
      if (node.nodeType === Node.TEXT_NODE) {
        out.appendChild(document.createTextNode(fill(node.textContent, scopes)))
        continue
      }
      if (node.nodeType !== Node.ELEMENT_NODE) continue
      const tag = node.tagName.toLowerCase()
      const sc = tag === 'template' ? node.getAttribute('data-sc') : null
      if (sc === 'for') {
        const list = resolve(scopes, single(node.getAttribute('list')) || '') || []
        const as = node.getAttribute('as') || 'item'
        list.forEach((item, index) => renderNodes(node.content, out, scopes.concat([{ [as]: item, $index: index }]), head))
        continue
      }
      if (sc === 'if') {
        const v = resolve(scopes, single(node.getAttribute('value')) || '')
        if (v && v !== 'false') renderNodes(node.content, out, scopes, head)
        continue
      }
      if (tag === 'helmet') {
        renderNodes(node, head, scopes, head)
        continue
      }
      const el = document.createElement(tag)
      for (const attr of Array.from(node.attributes)) {
        const name = attr.name
        const one = single(attr.value)
        if (/^on[a-z]+$/i.test(name) && one) {
          const fn = resolve(scopes, one)
          if (typeof fn === 'function') el.addEventListener(name.slice(2).toLowerCase(), fn)
          continue
        }
        if (one) {
          const v = resolve(scopes, one)
          if (v == null || v === false) continue
          el.setAttribute(name, v === true ? '' : String(v))
        } else {
          el.setAttribute(name, fill(attr.value, scopes))
        }
      }
      renderNodes(node, el, scopes, head)
      out.appendChild(el)
    }
  }

  async function view(file) {
    // <sc-for>/<sc-if> become <template>s, which the HTML parser keeps in
    // place even inside tables (it would move unknown elements out).
    const text = (await (await fetch(file)).text())
      .replace(/<sc-(for|if)\b/g, '<template data-sc="$1"')
      .replace(/<\/sc-(for|if)>/g, '</template>')
    const doc = new DOMParser().parseFromString(text, 'text/html')
    const markup = doc.querySelector('x-dc')
    const script = doc.querySelector('script[type="text/x-dc"]')
    document.title = (doc.title || file) + ' · reference'
    const props = JSON.parse(script.getAttribute('data-props') || '{}')
    // eslint-disable-next-line no-new-func
    const Component = new Function('DCLogic', script.textContent + '\nreturn Component')(DCLogic)
    const root = document.getElementById('root')
    const head = document.head
    let comp
    const render = () => {
      const vals = comp.renderVals()
      root.replaceChildren()
      renderNodes(markup, root, [vals], head)
    }
    comp = new Component(render)
    comp._render = render
    comp.state = comp.state || {}
    comp.props = props
    render()
  }

  window.dcView = view
})()
