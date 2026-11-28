import { useEffect, useRef, type ComponentProps } from "react"
import { cn } from "@/lib/utils"
import { animateLogoTurntable } from "./brand-logo-turntable"
import "./brand-logo.css"

export function BrandLogo({
  animation,
  className,
  ...props
}: ComponentProps<"svg"> & { animation?: "loading" | "waiting" }) {
  const markRef = useRef<SVGGElement>(null)
  const cubeRef = useRef<SVGGElement>(null)

  useEffect(() => {
    const mark = markRef.current
    const cube = cubeRef.current
    if (animation !== "loading" || !mark || !cube) return

    const reducedMotion = window.matchMedia("(prefers-reduced-motion: reduce)")
    let stop: (() => void) | undefined
    const updateAnimation = () => {
      stop?.()
      stop = reducedMotion.matches
        ? undefined
        : animateLogoTurntable(mark, cube)
    }
    updateAnimation()
    reducedMotion.addEventListener("change", updateAnimation)
    return () => {
      reducedMotion.removeEventListener("change", updateAnimation)
      stop?.()
    }
  }, [animation])

  return (
    <svg
      className={cn("brand-logo block shrink-0 rounded-[22.65625%]", className)}
      data-animation={animation}
      viewBox="0 0 1024 1024"
      aria-hidden={
        props["aria-label"] || props["aria-labelledby"] ? undefined : true
      }
      focusable="false"
      {...props}
    >
      <rect className="brand-logo-plate" width="1024" height="1024" rx="232" />
      <g transform="translate(512 530) scale(.86) translate(-512 -512)">
        <g ref={markRef} fill="none" strokeLinecap="round">
          <path
            className="brand-logo-frame"
            d="M252 362L512 212L772 362M252 362V662L512 812L772 662V362"
            pathLength="1"
            strokeWidth="60"
            strokeLinejoin="round"
          />
          <g className="brand-logo-spokes" strokeWidth="80">
            <path
              className="brand-logo-spoke"
              pathLength="1"
              d="M512 512V812"
            />
            <path
              className="brand-logo-spoke"
              pathLength="1"
              d="M512 512L772 362"
            />
            <path
              className="brand-logo-spoke"
              pathLength="1"
              d="M512 512L252 362"
            />
          </g>
        </g>
        {animation === "loading" && (
          <g ref={cubeRef} display="none" fill="none" strokeLinecap="round" />
        )}
        <circle className="brand-logo-hub" cx="512" cy="512" r="120" />
      </g>
    </svg>
  )
}
