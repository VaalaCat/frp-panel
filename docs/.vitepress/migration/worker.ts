/// <reference lib="webworker" />
import templateURL from './target.sqlite?url'
import wasmURL from 'sql.js/dist/sql-wasm.wasm?url'
import { convertSQLite } from './sqlite'

self.onmessage = async (event: MessageEvent<{ bytes: ArrayBuffer }>) => {
  try {
    self.postMessage({type:'progress',stage:'loading'})
    const response=await fetch(templateURL)
    if (!response.ok) throw new Error('template')
    const template=new Uint8Array(await response.arrayBuffer())
    self.postMessage({type:'progress',stage:'converting'})
    const result=await convertSQLite(new Uint8Array(event.data.bytes),template,wasmURL)
    self.postMessage({type:'result',result}, result.database ? [result.database.buffer] : [])
  } catch {
    self.postMessage({type:'error'})
  }
}
