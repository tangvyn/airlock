/** @type {import('tailwindcss').Config} */
export default {
  content: ['./index.html', './src/**/*.{js,ts,jsx,tsx}'],
  theme: {
    extend: {
      colors: {
        warm: {
          bg: '#F6F5F0',
          card: '#FFFFFF',
          panel: '#FAF9F5',
          border: '#E7E4DC',
          muted: '#78746B',
          ink: '#1F1E1B',
          primary: '#D94B43',
          primaryHover: '#C63D36',
        },
      },
    },
  },
  plugins: [],
};
