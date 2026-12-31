/** @type {import('tailwindcss').Config} */
module.exports = {
  content: [
    "./ui/templates/**/*.html",
    "./ui/static/js/**/*.js",
    "./ui/static/viewer/**/*.js",
    "./internal/routes/**/*.go"
  ],
  theme: {
    extend: {
      colors: {
        ivory: {
          DEFAULT: '#FBF7F0',
          deep: '#F3ECE0',
        },
        plum: {
          DEFAULT: '#3B2350',
          soft: '#553B6B',
          muted: '#614F70',
          dark: '#2D1A3D',
          mist: '#EDE5F5',
        },
        purple: {
          DEFAULT: '#6B3FA0',
          hover: '#573184',
        },
        lavender: '#B9A7E6',
        lilac: '#D9C2E9',
        sage: {
          DEFAULT: '#A8BFA0',
          soft: '#DCE7D8',
        },
        sky: '#BFDDF0',
        pink: '#F2C4D6',
        gold: '#C9A24B', // decoration only
        whatsapp: {
          DEFAULT: '#2F6B4F',
          hover: '#24553E',
          dark: '#1F4935',
        },
        ink: {
          DEFAULT: '#3B2350',
          body: '#43334F',
          muted: '#635470',
          dim: '#766782',
        },
        line: {
          DEFAULT: '#E2D8CE',
          strong: '#CBBDC9',
        },
      },
      fontFamily: {
        sans: ['Nunito', 'system-ui', '-apple-system', 'sans-serif'],
        serif: ['Fraunces', 'Georgia', 'serif'],
        display: ['Fraunces', 'Georgia', 'serif'],
        urdu: ['"Noto Nastaliq Urdu"', 'serif'],
      },
      borderRadius: {
        card: '18px',
        block: '22px',
        pill: '9999px',
      },
      boxShadow: {
        photo: '0 10px 28px -14px rgba(59, 35, 80, 0.20)',
        'photo-hover': '0 18px 36px -14px rgba(59, 35, 80, 0.26)',
        soft: '0 8px 24px -16px rgba(59, 35, 80, 0.16)',
      },
      fontSize: {
        hero: 'clamp(2.85rem, 5.8vw + 0.6rem, 4.75rem)',
        h1: 'clamp(2.2rem, 3.6vw + 0.6rem, 3.4rem)',
        h2: 'clamp(1.85rem, 2.5vw + 0.6rem, 2.65rem)',
        h3: 'clamp(1.25rem, 1.1vw + 0.75rem, 1.55rem)',
      },
    },
  },
  plugins: [
    require('@tailwindcss/typography'),
  ],
}
