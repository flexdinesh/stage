import { LaneScene } from '../scene/LaneScene'
import { HarnessList } from '../site/HarnessMark'
import { CopyCommand } from './CopyCommand'
import { extras, hero, points, ways } from './copy'
import './landing.css'

export function Landing() {
  return (
    <div className="lp">
      <section className="lp-hero" aria-labelledby="hero-title">
        <h1 id="hero-title">{hero.title}</h1>
        <div className="lp-hero__row">
          <div>
            <p className="lp-lede">{hero.body}</p>
            <HarnessList size={17} />
          </div>
          <div className="lp-hero__install">
            <CopyCommand command={hero.install} />
            <p>
              {hero.installNote} <a href={hero.otherInstalls.href}>{hero.otherInstalls.text}</a>
            </p>
          </div>
        </div>
      </section>

      <section className="lp-run" aria-label="Two ways to run stage">
        <LaneScene />
        <fieldset className="lp-ways">
          <legend className="lp-hidden">Show the example tree</legend>
          {ways.map((way) => (
            <div key={way.id} className="lp-way">
              <input type="radio" name="run" id={way.id} defaultChecked={way.id === 'run-many'} />
              <h2>
                <label htmlFor={way.id}>{way.title}</label> <span>{way.note}</span>
              </h2>
              <p>{way.body}</p>
              <a href={way.link.href}>{way.link.text}</a>
            </div>
          ))}
        </fieldset>
      </section>

      <section className="lp-points" aria-label="What stage does">
        {points.map((point) => (
          <div key={point.title}>
            <h2>{point.title}</h2>
            <p>{point.body}</p>
            <a href={point.link.href}>{point.link.text}</a>
          </div>
        ))}
      </section>

      <section className="lp-extras" aria-label="Also in stage">
        {extras.map((extra) => (
          <div key={extra.title}>
            <h3>
              <a href={extra.href}>{extra.title}</a>
            </h3>
            <p>{extra.body}</p>
          </div>
        ))}
      </section>
    </div>
  )
}
