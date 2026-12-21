/**
 * Quién se queda un tirón vertical: el pull-to-refresh de la app (#139) o el
 * elemento sobre el que nace el gesto (#1983).
 *
 * El pull-to-refresh escucha en `window`, así que ve TODOS los gestos de la
 * página. `touch-action` no le afecta: esa propiedad solo gobierna los gestos
 * que gestiona el navegador, no los `touchstart` que escucha el JS. Por eso el
 * mapa de topología, que declara `touch-action: none` precisamente para
 * quedarse los arrastres, veía cómo un arrastre hacia abajo acababa en
 * `window.location.reload()`.
 *
 * La regla, entonces, es respetar a mano lo que el navegador ya respeta: si
 * algo en la cadena de ancestros ha dicho que el pan vertical no es del
 * navegador, el tirón tampoco es de la app.
 */

/**
 * ¿Deja este valor computado de `touch-action` que el navegador haga pan
 * hacia abajo?
 *
 * Se mira el valor computado, que ya viene resuelto a palabras sueltas
 * (`none`, `pan-y pinch-zoom`, `manipulation`...), y solo cuentan las que
 * incluyen el eje vertical hacia abajo. `pan-x` o `pan-up` significan que el
 * elemento se queda el tirón hacia abajo igual que `none`.
 */
export function allowsDownwardPan(touchAction: string): boolean {
  return /\b(auto|manipulation|pan-y|pan-down)\b/.test(touchAction)
}

/**
 * ¿Hay alguien en la cadena que se quede el tirón?
 *
 * Recibe los `touch-action` del elemento tocado y de sus ancestros, en ese
 * orden, en vez de leer el DOM: así la decisión es una función pura y el
 * componente se queda solo con la parte de recorrer padres.
 */
export function pullIsClaimed(touchActions: readonly string[]): boolean {
  return touchActions.some((ta) => !allowsDownwardPan(ta))
}
